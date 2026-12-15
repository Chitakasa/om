// Package backup copies a workspace's data (its named volumes and the data folders its services mount) into a folder
// of plain tar files with a manifest of their SHA-256, checks such a folder, and puts the data back.
//
// The copy is made by a short-lived helper container (om's pinned Alpine image) that mounts the volume or folder and
// runs tar: inside the engine's user namespace, so files owned by a rootless container's sub-users keep their owners,
// and the same on Linux and inside a Podman VM. Services are stopped while their data is copied (a consistent copy)
// unless the caller asks for a live one. Git already keeps the workspace's own files: a folder with tracked files is
// left out, and so is anything outside the workspace folder; the manifest lists what was left out and why.
// Off-site copies are left to the tools made for them (borg, restic, rclone): a backup is an ordinary folder.
package backup

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Chitakasa/om/internal/labels"
)

// Format is the manifest's format number.
const Format = 1

// ManifestFile is the manifest's name in a backup folder.
const ManifestFile = "manifest.json"

// Manifest describes one backup.
type Manifest struct {
	Format      int    `json:"format"`
	OM          string `json:"om"`
	Workspace   string `json:"workspace"`
	Created     string `json:"created"`
	Commit      string `json:"commit,omitempty"`
	Dirty       bool   `json:"dirty,omitempty"`
	Live        bool   `json:"live"`
	Items       []Item `json:"items"`
	NotIncluded []Skip `json:"not_included"`
}

// Item is one tar file of a backup.
type Item struct {
	Kind   string `json:"kind"`   // "volume" or "folder"
	Folder string `json:"folder"` // the compose folder (service) that uses it
	Name   string `json:"name"`   // the volume's name, or the folder's path inside the workspace (forward slashes)
	Key    string `json:"key,omitempty"`
	File   string `json:"file"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Skip is something a service mounts that the backup does not hold, and why.
type Skip struct {
	Folder string `json:"folder"`
	Source string `json:"source"`
	Reason string `json:"reason"`
}

// Mount is a volume or a data folder to copy.
type Mount struct {
	Kind   string // "volume" or "folder"
	Folder string // the compose folder (service) that uses it
	Name   string // the volume's name, or the folder's path inside the workspace (forward slashes)
	Key    string // the compose file's key for the volume, to recreate it with compose's labels
	Source string // what the helper mounts: the volume's name or the folder's host path
}

// Folder is one compose folder of the workspace: its name, its containers and its resolved compose config.
type Folder struct {
	Name       string
	Containers []string
	Config     map[string]any
}

var (
	stampRE = regexp.MustCompile(`^\d{8}T\d{6}Z$`)
	fileRE  = regexp.MustCompile(`^(volume|folder)-[A-Za-z0-9_.-]{1,120}\.tar$`)
	unsafe  = regexp.MustCompile(`[^A-Za-z0-9_.-]`)
)

// Stamp is a backup folder's name for a time.
func Stamp(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

// IsStamp reports a backup folder name.
func IsStamp(s string) bool { return stampRE.MatchString(s) }

// FileName is the tar file of a mount: readable, unique, and a plain name (never a path).
func FileName(m Mount) string {
	if m.Kind == "volume" {
		return "volume-" + clip(unsafe.ReplaceAllString(m.Name, "_")) + ".tar"
	}
	sum := sha256.Sum256([]byte(m.Name))
	return "folder-" + clip(unsafe.ReplaceAllString(strings.ReplaceAll(m.Name, "/", "_"), "_")) + "-" + hex.EncodeToString(sum[:4]) + ".tar"
}

func clip(s string) string {
	if len(s) > 100 {
		return s[:100]
	}
	return s
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// Plan lists a compose folder's volumes and data folders to copy, and what it leaves out. inGit reports a path
// inside the workspace that git keeps (a folder with tracked files).
func Plan(f Folder, ws, root string, inGit func(abs string) bool) ([]Mount, []Skip) {
	var mounts []Mount
	var skips []Skip
	services, _ := f.Config["services"].(map[string]any)
	top, _ := f.Config["volumes"].(map[string]any)
	names := make([]string, 0, len(services))
	for n := range services {
		names = append(names, n)
	}
	sort.Strings(names)
	root = filepath.Clean(root)
	for _, n := range names {
		svc, _ := services[n].(map[string]any)
		list, _ := svc["volumes"].([]any)
		dumped := str(labels.Service(svc)[DumpLabel]) != ""
		off := strings.EqualFold(strings.TrimSpace(str(labels.Service(svc)[OffLabel])), "off")
		for _, v := range list {
			vm, _ := v.(map[string]any)
			src := str(vm["source"])
			if off && (str(vm["type"]) == "volume" || str(vm["type"]) == "bind") {
				skips = append(skips, Skip{f.Name, firstOf(src, str(vm["target"])), "left out on purpose (" + OffLabel + "=off)"})
				continue
			}
			if dumped && (str(vm["type"]) == "volume" || str(vm["type"]) == "bind") {
				// A live copy of a database's files may not even start; its own dump is the consistent copy.
				skips = append(skips, Skip{f.Name, firstOf(src, str(vm["target"])), "its " + DumpLabel + " dump is the copy"})
				continue
			}
			switch str(vm["type"]) {
			case "volume":
				if src == "" {
					skips = append(skips, Skip{f.Name, str(vm["target"]), "an anonymous volume (no name to restore it under)"})
					continue
				}
				name := ws + "_" + src
				if def, ok := top[src].(map[string]any); ok && str(def["name"]) != "" {
					name = str(def["name"])
				}
				mounts = append(mounts, Mount{Kind: "volume", Folder: f.Name, Name: name, Key: src, Source: name})
			case "bind":
				abs := filepath.Clean(src)
				rel, err := filepath.Rel(root, abs)
				switch {
				case err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || !filepath.IsAbs(abs):
					skips = append(skips, Skip{f.Name, src, "outside the workspace folder"})
					continue
				case rel == ".":
					skips = append(skips, Skip{f.Name, src, "the whole workspace folder (kept in git)"})
					continue
				}
				st, err := os.Stat(abs)
				switch {
				case err != nil:
					skips = append(skips, Skip{f.Name, src, "does not exist"})
				case !st.IsDir():
					skips = append(skips, Skip{f.Name, src, "a single file (keep it in git)"})
				case inGit != nil && inGit(abs):
					skips = append(skips, Skip{f.Name, src, "kept in git"})
				default:
					mounts = append(mounts, Mount{Kind: "folder", Folder: f.Name, Name: filepath.ToSlash(rel), Source: abs})
				}
			}
		}
	}
	return dedupe(mounts), skips
}

func dedupe(ms []Mount) []Mount {
	seen := map[string]bool{}
	var out []Mount
	for _, m := range ms {
		if k := m.Kind + "\x00" + m.Name; !seen[k] {
			seen[k] = true
			out = append(out, m)
		}
	}
	return out
}

// Runner runs an engine command line and returns what it printed and its exit code.
type Runner func(argv []string) (string, int)

// Engine is what a backup needs from the container engine.
type Engine struct {
	RT, Image string
	Run       Runner
	// HostPath turns a host path into the form the engine's -v takes (settings.ComposePath).
	HostPath func(string) string
	// Running reports a running container; Start starts containers through the engine's lifecycle (om's
	// oom_score_adj rule); Stop stops them.
	Running func(name string) bool
	Start   func(names []string) bool
	Stop    func(names []string) bool
	// Dump runs cmd (sh -c) inside a container and writes its stdout to file; Feed runs cmd there with file as its
	// stdin. Both answer what the command printed on stderr and its exit code. Ready waits for a started container to
	// run and, if it has a health check, to be healthy.
	Dump  func(container, cmd, file string) (string, int)
	Feed  func(container, cmd, file string) (string, int)
	Ready func(container string) bool
}

func (e Engine) host(p string) string {
	if e.HostPath != nil {
		return e.HostPath(p)
	}
	return p
}

func (e Engine) src(m Mount) string {
	if m.Kind == "volume" {
		return m.Source
	}
	return e.host(m.Source)
}

// helper is the start of every helper container: no network, read-only root, no SELinux relabelling of the user's
// folders, and only the capabilities tar needs.
func (e Engine) helper(caps ...string) []string {
	argv := []string{e.RT, "run", "--rm", "--network", "none", "--read-only", "--security-opt", "label=disable", "--cap-drop", "ALL"}
	for _, c := range caps {
		argv = append(argv, "--cap-add", c)
	}
	return argv
}

// SaveArgs is the helper that writes a mount's tar file into dir.
func (e Engine) SaveArgs(m Mount, dir, file string) []string {
	return append(e.helper("DAC_OVERRIDE", "DAC_READ_SEARCH"),
		"-v", e.src(m)+":/data:ro", "-v", e.host(dir)+":/out", e.Image, "tar", "-C", "/data", "-cf", "/out/"+file, ".")
}

// RestoreArgs is the helper that empties a mount and unpacks its tar file from dir into it.
func (e Engine) RestoreArgs(m Mount, dir, file string) []string {
	return append(e.helper("CHOWN", "DAC_OVERRIDE", "DAC_READ_SEARCH", "FOWNER", "FSETID"),
		"-v", e.src(m)+":/data", "-v", e.host(dir)+":/in:ro", e.Image,
		"sh", "-c", `find /data -mindepth 1 -delete && tar -C /data -xpf "/in/$1"`, "sh", file)
}

// ReadArgs is the helper that lists the SHA-256 of every file of a mount, read-only: what a restore is checked by.
func (e Engine) ReadArgs(m Mount) []string {
	return append(e.helper("DAC_OVERRIDE", "DAC_READ_SEARCH"),
		"-v", e.src(m)+":/data:ro", e.Image, "sh", "-c", `cd /data && find . -type f -exec sha256sum {} +`)
}

// restored checks that the files of the tar file are in the mount as they were packed. An engine that answered
// "done" and put nothing back is caught here. A name sha256sum would print escaped is not checked.
func (e Engine) restored(m Mount, dir, file string) error {
	f, err := os.Open(filepath.Join(dir, file))
	if err != nil {
		return err
	}
	defer f.Close()
	want := map[string]string{}
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		name := strings.TrimPrefix(h.Name, "./")
		if h.Typeflag != tar.TypeReg || strings.ContainsAny(name, "\\\n") {
			continue
		}
		sum := sha256.New()
		if _, err := io.Copy(sum, tr); err != nil {
			return err
		}
		want[name] = hex.EncodeToString(sum.Sum(nil))
	}
	out, code := e.Run(e.ReadArgs(m))
	if code != 0 {
		return fmt.Errorf("could not read it back (exit %d): %s", code, lastLines(out))
	}
	have := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if i := strings.Index(line, "  "); i == 64 {
			have[strings.TrimPrefix(line[i+2:], "./")] = line[:i]
		}
	}
	var bad []string
	for name, sum := range want {
		if have[name] != sum {
			bad = append(bad, name)
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		if len(bad) > 3 {
			bad = append(bad[:3], "…")
		}
		return fmt.Errorf("not put back as packed: %s", strings.Join(bad, ", "))
	}
	return nil
}

// Options are a backup's settings.
type Options struct {
	Base, Workspace, Root, OM string
	Commit                    string
	Dirty, Live               bool
	Now                       time.Time
	Out                       io.Writer
}

func (o Options) say(format string, a ...any) {
	if o.Out != nil {
		fmt.Fprintf(o.Out, format+"\n", a...)
	}
}

// ErrNothing: the workspace has no volume or data folder to copy.
var ErrNothing = errors.New("nothing to back up: no service keeps a named volume or a data folder inside the workspace")

// Create copies the folders' data into a new backup folder under Base/<workspace>/ and returns its path. A failure
// removes the half-made folder; stopped services are started again in every case.
func Create(e Engine, o Options, folders []Folder, inGit func(string) bool) (string, Manifest, error) {
	m := Manifest{Format: Format, OM: o.OM, Workspace: o.Workspace, Created: o.Now.UTC().Format(time.RFC3339), Commit: o.Commit,
		Dirty: o.Dirty, Live: o.Live, Items: []Item{}, NotIncluded: []Skip{}}
	var mounts []Mount
	var dumps []Dump
	using := map[string]bool{}
	for _, f := range folders {
		ms, sk := Plan(f, o.Workspace, o.Root, inGit)
		mounts = append(mounts, ms...)
		m.NotIncluded = append(m.NotIncluded, sk...)
		if len(ms) > 0 {
			using[f.Name] = true
		}
		ds, problems := Dumps(f)
		if len(problems) > 0 {
			return "", m, fmt.Errorf("%s: %s", f.Name, strings.Join(problems, "; "))
		}
		dumps = append(dumps, ds...)
	}
	mounts = dedupe(mounts)
	if len(mounts) == 0 && len(dumps) == 0 {
		return "", m, ErrNothing
	}
	if e.Image == "" && len(mounts) > 0 {
		return "", m, errors.New("om's helper image is unknown (core/compose.yml has no alpine image)")
	}
	if len(dumps) > 0 && e.Dump == nil {
		return "", m, errors.New("this engine cannot run a dump")
	}
	for _, d := range dumps {
		if e.Running != nil && !e.Running(d.Container) {
			return "", m, fmt.Errorf("%s makes its own copy (%s) and must run for it: om start %s, then back up again", d.Service, DumpLabel, d.Folder)
		}
	}
	dir := filepath.Join(o.Base, o.Workspace, Stamp(o.Now))
	if _, err := os.Stat(dir); err == nil {
		return "", m, fmt.Errorf("%s already exists: wait a second and try again", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", m, err
	}
	keep := map[string]bool{} // a service that makes its own copy keeps running
	for _, d := range dumps {
		keep[d.Container] = true
		file := DumpFile(d.Service)
		o.say("  ↳ dump of %s: %s", d.Service, d.Cmd)
		if errText, code := e.Dump(d.Container, d.Cmd, filepath.Join(dir, file)); code != 0 {
			os.RemoveAll(dir)
			return "", m, fmt.Errorf("the dump of %s failed (exit %d): %s", d.Service, code, lastLines(errText))
		}
		size, sum, err := Hash(filepath.Join(dir, file))
		if err != nil {
			os.RemoveAll(dir)
			return "", m, fmt.Errorf("the dump of %s did not work: the engine said it was done, but nothing was written (%v)", d.Service, err)
		}
		if size == 0 {
			os.RemoveAll(dir)
			return "", m, fmt.Errorf("the dump of %s printed nothing: %s must write the copy to its standard output", d.Service, DumpLabel)
		}
		m.Items = append(m.Items, Item{Kind: "dump", Folder: d.Folder, Name: d.Service, File: file, Size: size, SHA256: sum})
	}
	stopped := stopFolders(e, o, folders, using, keep)
	defer startAgain(e, o, stopped)
	for _, mt := range mounts {
		file := FileName(mt)
		o.say("  ↳ %s %s", mt.Kind, mt.Name)
		if out, code := e.Run(e.SaveArgs(mt, dir, file)); code != 0 {
			os.RemoveAll(dir)
			return "", m, fmt.Errorf("copying %s %s failed (exit %d): %s", mt.Kind, mt.Name, code, strings.TrimSpace(out))
		}
		size, sum, err := Hash(filepath.Join(dir, file))
		if err != nil {
			os.RemoveAll(dir)
			return "", m, fmt.Errorf("copying %s %s did not work: the engine said it was done, but nothing was written (%v)", mt.Kind, mt.Name, err)
		}
		m.Items = append(m.Items, Item{Kind: mt.Kind, Folder: mt.Folder, Name: mt.Name, Key: mt.Key, File: file, Size: size, SHA256: sum})
	}
	if err := writeManifest(dir, m); err != nil {
		os.RemoveAll(dir)
		return "", m, err
	}
	return dir, m, nil
}

// stopFolders stops the running containers of the folders that have data (unless the backup is live) and returns them.
func stopFolders(e Engine, o Options, folders []Folder, using, keep map[string]bool) []string {
	if o.Live {
		return nil
	}
	var names []string
	for _, f := range folders {
		if !using[f.Name] {
			continue
		}
		for _, c := range f.Containers {
			if !keep[c] && e.Running != nil && e.Running(c) {
				names = append(names, c)
			}
		}
	}
	if len(names) > 0 {
		o.say("  ■ Stopping %s for a moment", strings.Join(names, ", "))
		if e.Stop != nil {
			e.Stop(names)
		}
	}
	return names
}

func startAgain(e Engine, o Options, names []string) {
	if len(names) == 0 || e.Start == nil {
		return
	}
	o.say("  ▶ Starting %s again", strings.Join(names, ", "))
	if !e.Start(names) && !e.Start(names) { // once more: a hiccup of the engine must not leave a service down
		o.say("  ⚠ Could not start %s again: run `om start`", strings.Join(names, ", "))
		return
	}
	// Started is not up: a container that cannot use what it was given dies a moment later, and "✓" must not be said then.
	if e.Ready != nil {
		for _, n := range names {
			if !e.Ready(n) {
				o.say("  ⚠ %s was started again but is not up: `om status`, and `om logs` for why", n)
			}
		}
	}
}

func writeManifest(dir string, m Manifest) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ManifestFile), append(b, '\n'), 0o600)
}

// Read reads a backup folder's manifest.
func Read(dir string) (Manifest, error) {
	var m Manifest
	b, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("%s: %v", ManifestFile, err)
	}
	if m.Format != Format {
		return m, fmt.Errorf("%s: format %d, this om reads %d", ManifestFile, m.Format, Format)
	}
	return m, nil
}

// Hash returns a file's size and SHA-256.
func Hash(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// Verify re-reads every file of a backup against its manifest and returns the manifest and the problems found.
func Verify(dir string) (Manifest, []string) {
	m, err := Read(dir)
	if err != nil {
		return m, []string{err.Error()}
	}
	var problems []string
	if len(m.Items) == 0 {
		problems = append(problems, "the manifest lists no files")
	}
	for _, it := range m.Items {
		switch {
		case it.Kind == "dump" && (!dumpFileRE.MatchString(it.File) || !serviceRE.MatchString(it.Name)):
			problems = append(problems, fmt.Sprintf("%q is not a dump a backup holds", it.File))
			continue
		case it.Kind != "dump" && (!fileRE.MatchString(it.File) || (it.Kind != "volume" && it.Kind != "folder")):
			problems = append(problems, fmt.Sprintf("%q is not a file name a backup uses", it.File))
			continue
		}
		if it.Kind == "folder" && !safeRel(it.Name) {
			problems = append(problems, fmt.Sprintf("folder %q is not a path inside the workspace", it.Name))
			continue
		}
		size, sum, err := Hash(filepath.Join(dir, it.File))
		switch {
		case err != nil:
			problems = append(problems, it.File+": "+err.Error())
		case size != it.Size || sum != it.SHA256:
			problems = append(problems, it.File+": its content changed since the backup was made")
		}
	}
	return m, problems
}

// safeRel reports a relative path with no way out of the folder it is joined to.
func safeRel(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") || strings.Contains(rel, ":") {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// Entry is one backup in a listing.
type Entry struct {
	Stamp    string
	Dir      string
	Manifest Manifest
	Err      error
}

// Size is the total of the entry's files.
func (e Entry) Size() int64 {
	var n int64
	for _, it := range e.Manifest.Items {
		n += it.Size
	}
	return n
}

// List returns a workspace's backups under base, newest first.
func List(base, ws string) []Entry {
	ents, _ := os.ReadDir(filepath.Join(base, ws))
	var out []Entry
	for _, d := range ents {
		if !d.IsDir() || !IsStamp(d.Name()) {
			continue
		}
		dir := filepath.Join(base, ws, d.Name())
		m, err := Read(dir)
		if err == nil && m.Workspace != ws {
			err = fmt.Errorf("it belongs to workspace %q", m.Workspace)
		}
		out = append(out, Entry{Stamp: d.Name(), Dir: dir, Manifest: m, Err: err})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Stamp > out[j].Stamp })
	return out
}

// Prune keeps the newest keep good backups of a workspace and removes the older ones. Only folders that are
// backups of this workspace are touched; one that cannot be read is left for the user to look at.
func Prune(base, ws string, keep int) ([]string, error) {
	if keep < 1 {
		keep = 1
	}
	var removed []string
	good := 0
	for _, e := range List(base, ws) {
		if e.Err != nil {
			continue
		}
		good++
		if good <= keep {
			continue
		}
		if err := os.RemoveAll(e.Dir); err != nil {
			return removed, err
		}
		removed = append(removed, e.Stamp)
	}
	return removed, nil
}

// Resolve finds a backup folder from what the user typed: a stamp of this workspace's backups, or a path.
func Resolve(base, ws, arg string) (string, error) {
	dir := arg
	if IsStamp(arg) {
		dir = filepath.Join(base, ws, arg)
	}
	if _, err := os.Stat(filepath.Join(dir, ManifestFile)); err != nil {
		return "", fmt.Errorf("%s is not a backup (no %s)", arg, ManifestFile)
	}
	return dir, nil
}

// Restore puts a verified backup's data back: the services using it are stopped, every volume and folder is
// emptied and unpacked, and the containers that were running are started again.
func Restore(e Engine, o Options, dir string, folders []Folder) error {
	m, problems := Verify(dir)
	if len(problems) > 0 {
		return fmt.Errorf("the backup does not check out: %s", strings.Join(problems, "; "))
	}
	if m.Workspace != o.Workspace {
		return fmt.Errorf("the backup is of workspace %q, not %q", m.Workspace, o.Workspace)
	}
	if e.Image == "" {
		return errors.New("om's helper image is unknown (core/compose.yml has no alpine image)")
	}
	using := map[string]bool{}
	for _, it := range m.Items {
		using[it.Folder] = true
	}
	stopped := stopFolders(e, Options{Out: o.Out}, folders, using, nil)
	started := false
	defer func() {
		if !started {
			startAgain(e, o, stopped)
		}
	}()
	for _, it := range m.Items {
		if it.Kind == "dump" {
			continue // fed once the service runs again, below
		}
		mt := Mount{Kind: it.Kind, Folder: it.Folder, Name: it.Name, Key: it.Key, Source: it.Name}
		if it.Kind == "volume" {
			if _, code := e.Run([]string{e.RT, "volume", "inspect", it.Name}); code != 0 {
				create := []string{e.RT, "volume", "create"}
				if it.Key != "" {
					create = append(create, "--label", "com.docker.compose.project="+o.Workspace, "--label", "com.docker.compose.volume="+it.Key)
				}
				if out, code := e.Run(append(create, it.Name)); code != 0 {
					return fmt.Errorf("creating volume %s failed: %s", it.Name, strings.TrimSpace(out))
				}
			}
		} else {
			mt.Source = filepath.Join(o.Root, filepath.FromSlash(it.Name))
			if err := os.MkdirAll(mt.Source, 0o755); err != nil {
				return err
			}
		}
		o.say("  ↳ %s %s", it.Kind, it.Name)
		if out, code := e.Run(e.RestoreArgs(mt, dir, it.File)); code != 0 {
			return fmt.Errorf("restoring %s %s failed (exit %d): %s", it.Kind, it.Name, code, strings.TrimSpace(out))
		}
		if err := e.restored(mt, dir, it.File); err != nil {
			return fmt.Errorf("restoring %s %s did not work: %v", it.Kind, it.Name, err)
		}
	}
	startAgain(e, o, stopped)
	started = true
	return feedDumps(e, o, dir, m, folders)
}

// feedDumps gives each dump of the backup to its service's om.backup.restore, once the service runs (and, with a
// health check, is healthy). A service with no restore command is told where its dump is.
func feedDumps(e Engine, o Options, dir string, m Manifest, folders []Folder) error {
	now := map[string]Dump{}
	for _, f := range folders {
		ds, _ := Dumps(f)
		for _, d := range ds {
			now[d.Service] = d
		}
	}
	for _, it := range m.Items {
		if it.Kind != "dump" {
			continue
		}
		path := filepath.Join(dir, it.File)
		d, ok := now[it.Name]
		if !ok || d.Restore == "" {
			o.say("  ⓘ %s: its dump is %s; restore it with the database's own tool (or set %s)", it.Name, path, RestoreLabel)
			continue
		}
		if e.Ready != nil && !e.Ready(d.Container) {
			return fmt.Errorf("%s is not running (or not healthy), so its dump was not restored: it is %s", it.Name, path)
		}
		if e.Feed == nil {
			return errors.New("this engine cannot restore a dump")
		}
		o.say("  ↳ dump of %s: %s", it.Name, d.Restore)
		if errText, code := e.Feed(d.Container, d.Restore, path); code != 0 {
			return fmt.Errorf("restoring the dump of %s failed (exit %d): %s (the dump is %s)", it.Name, code, lastLines(errText), path)
		}
	}
	return nil
}

// lastLines is the end of what a command printed, for an error message.
func lastLines(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "(it printed nothing)"
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 5 {
		lines = lines[len(lines)-5:]
	}
	return strings.Join(lines, " | ")
}
