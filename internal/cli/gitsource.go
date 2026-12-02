package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Chitakasa/om/internal/py"
	"github.com/Chitakasa/om/internal/scaffold"
	"github.com/Chitakasa/om/internal/workspace"
)

// A service added with `om add --git` keeps where it came from in .om-source.json: the repository, the branch or tag
// it follows, the commit it holds, and where the copy lives in the service folder ("src" for a Dockerfile repository,
// whose compose file om writes; "." for a repository with its own compose file). The copy has no .git of its own, so the
// workspace's repository holds plain files. `om update` fetches the ref again and replaces the copy.

const sourceFile = ".om-source.json"

type gitSource struct {
	URL        string `json:"url"`
	Ref        string `json:"ref"`
	Commit     string `json:"commit"`
	Path       string `json:"path"`
	ComposeSHA string `json:"compose_sha,omitempty"` // the repository's own compose file as it came (path ".")
}

var (
	gitURLRE = regexp.MustCompile(`^(https://|ssh://|git@[A-Za-z0-9.-]+:|file://|/)[^\s]{1,500}$`)
	gitRefRE = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_./-]{0,199}$`)
	exposeRE = regexp.MustCompile(`(?mi)^\s*EXPOSE\s+(\d{1,5})`)
)

func checkGit(url, ref string) error {
	if !gitURLRE.MatchString(url) {
		return errors.New("--git: an https://, ssh://, git@host: or file:// address, or a full path")
	}
	if ref != "" && (!gitRefRE.MatchString(ref) || strings.Contains(ref, "..")) {
		return errors.New("--ref: a branch or tag name")
	}
	return nil
}

// repoName is a service name from a repository address: its last part, without .git.
func repoName(url string) string {
	base := strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
	if i := strings.LastIndexAny(base, "/:"); i >= 0 {
		base = base[i+1:]
	}
	return defaultServiceName(base)
}

// gitFetch clones ref (or the default branch) of url, one commit deep, into a new temporary folder's src/ and drops
// its .git. It returns the folder and the commit.
func (a *App) gitFetch(url, ref string) (string, string, error) {
	tmp, err := os.MkdirTemp("", "om-git-")
	if err != nil {
		return "", "", err
	}
	src := filepath.Join(tmp, "src")
	argv := []string{"git", "-c", "advice.detachedHead=false", "clone", "--quiet", "--depth", "1"}
	if ref != "" {
		argv = append(argv, "--branch", ref)
	}
	if r := a.Run(append(argv, "--", url, src)); r.Code != 0 {
		os.RemoveAll(tmp)
		return "", "", fmt.Errorf("git clone %s: %s", url, lastRunes(py.Strip(r.Stderr+r.Stdout), 300))
	}
	commit := py.Strip(a.Run([]string{"git", "-C", src, "rev-parse", "HEAD"}).Stdout)
	if err := os.RemoveAll(filepath.Join(src, ".git")); err != nil || commit == "" {
		os.RemoveAll(tmp)
		return "", "", fmt.Errorf("git clone %s: no commit", url)
	}
	return tmp, commit, nil
}

func fileSHA(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// prepareGitSource decides how a fetched repository comes in: through its own compose file, or through a compose file
// om writes around its Dockerfile (build: ./src, the port from --port or its EXPOSE). It returns the folder to import
// and the source record.
func prepareGitSource(tmp, name string, port int) (string, gitSource, error) {
	src := filepath.Join(tmp, "src")
	if cf, ok := workspace.FindComposeFile(src); ok {
		return src, gitSource{Path: ".", ComposeSHA: fileSHA(cf)}, nil
	}
	df := ""
	for _, n := range []string{"Containerfile", "Dockerfile"} {
		if st, err := os.Stat(filepath.Join(src, n)); err == nil && st.Mode().IsRegular() {
			df = n
			break
		}
	}
	if df == "" {
		return "", gitSource{}, errors.New("the repository has no compose file and no Dockerfile at its top: om cannot tell what to run")
	}
	if port == 0 {
		b, _ := os.ReadFile(filepath.Join(src, df))
		if m := exposeRE.FindSubmatch(b); m != nil {
			fmt.Sscanf(string(m[1]), "%d", &port)
		}
	}
	if port < 1 || port > 65535 {
		return "", gitSource{}, fmt.Errorf("its %s has no EXPOSE: give the port it listens on with --port", df)
	}
	build := "build: ./src"
	if df == "Containerfile" {
		build = "build:\n      context: ./src\n      dockerfile: Containerfile"
	}
	text := fmt.Sprintf("services:\n  %s:\n    %s\n    expose:\n      - \"%d\"\n", name, build, port)
	if err := os.WriteFile(filepath.Join(tmp, "compose.yml"), []byte(text), 0o644); err != nil {
		return "", gitSource{}, err
	}
	return tmp, gitSource{Path: "src"}, nil
}

// addFromGit is `om add [name] --git <url> [--ref <ref>]`: fetch, then the `om add --from` path, then the record.
func (a *App) addFromGit(root, wsID string, ns Namespace, args scaffold.AddArgs) error {
	url, ref := ns.Str("git"), ns.Str("ref")
	if err := checkGit(url, ref); err != nil {
		return Die("%s", err)
	}
	if args.Name == "" {
		args.Name = repoName(url)
	}
	a.p("  ⬇ Fetching %s%s...", url, map[bool]string{true: " (" + ref + ")", false: ""}[ref != ""])
	tmp, commit, err := a.gitFetch(url, ref)
	if err != nil {
		return Die("%s", err)
	}
	defer os.RemoveAll(tmp)
	from, rec, err := prepareGitSource(tmp, args.Name, args.Port)
	if err != nil {
		return Die("%s", err)
	}
	args.Port = 0 // the compose file says it now
	ns["from_label"] = "the git repository " + url
	if err := a.cmdAddFrom(root, wsID, ns, args, from); err != nil {
		return err
	}
	rec.URL, rec.Ref, rec.Commit = url, ref, commit
	dest := filepath.Join(root, "services", strings.ToLower(args.Name))
	if err := writeSource(dest, rec); err != nil {
		return Die("%s", err)
	}
	a.p("  Source: %s @ %s. `om update %s` fetches it again and rebuilds.", url, commit[:min(12, len(commit))], strings.ToLower(args.Name))
	return nil
}

func writeSource(dir string, s gitSource) error {
	return os.WriteFile(filepath.Join(dir, sourceFile), []byte(py.Dumps(map[string]any{"url": s.URL, "ref": s.Ref, "commit": s.Commit,
		"path": s.Path, "compose_sha": s.ComposeSHA})+"\n"), 0o644)
}

func readSource(dir string) (gitSource, bool) {
	var s gitSource
	b, err := os.ReadFile(filepath.Join(dir, sourceFile))
	if err != nil || json.Unmarshal(b, &s) != nil || checkGit(s.URL, s.Ref) != nil || (s.Path != "src" && s.Path != ".") {
		return gitSource{}, false
	}
	return s, true
}

// copyTree copies the files of src into dst (made as needed), keeping modes; symbolic links are copied as links.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(to, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			t, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(t, to)
		}
		return copyFile(p, to, info.Mode().Perm())
	})
}

// refreshSource fetches a git-sourced service again. Dry: says whether the ref moved. Otherwise replaces the copy:
// src/ whole (om's compose file is outside it); or, for a repository with its own compose file, everything but that
// file (om edited it) and the record, with a warning when the repository changed its compose file.
func (a *App) refreshSource(dir string, dry bool) error {
	s, ok := readSource(dir)
	if !ok {
		return nil
	}
	name := filepath.Base(dir)
	if dry {
		ref := s.Ref
		if ref == "" {
			ref = "HEAD"
		}
		r := a.Run([]string{"git", "ls-remote", "--", s.URL, ref})
		head := strings.Fields(py.Strip(r.Stdout) + " ")[0]
		switch {
		case r.Code != 0 || head == "":
			a.p("  %s: cannot read %s (%s)", name, s.URL, lastRunes(py.Strip(r.Stderr), 120))
		case head != s.Commit:
			a.p("  %s  %s → %s  [git %s%s]", name, s.Commit[:min(12, len(s.Commit))], head[:min(12, len(head))], s.URL, map[bool]string{true: " " + s.Ref, false: ""}[s.Ref != ""])
		}
		return nil
	}
	tmp, commit, err := a.gitFetch(s.URL, s.Ref)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if commit == s.Commit {
		a.p("  %s: %s is still at %s.", name, s.URL, commit[:min(12, len(commit))])
		return nil
	}
	src := filepath.Join(tmp, "src")
	if s.Path == "src" {
		if err := os.RemoveAll(filepath.Join(dir, "src")); err != nil {
			return err
		}
		if err := copyTree(src, filepath.Join(dir, "src")); err != nil {
			return err
		}
	} else {
		mine, _ := workspace.FindComposeFile(dir)
		theirs, _ := workspace.FindComposeFile(src)
		keep := map[string]bool{filepath.Base(mine): true, sourceFile: true}
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if !keep[e.Name()] {
				if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
					return err
				}
			}
		}
		ents, _ = os.ReadDir(src)
		for _, e := range ents {
			if e.Name() == filepath.Base(theirs) || keep[e.Name()] {
				continue
			}
			if err := copyTree(filepath.Join(src, e.Name()), filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
		if sha := fileSHA(theirs); sha != s.ComposeSHA {
			a.p("  \033[33m%s: the repository changed its compose file; yours (which om edited) is kept. See what changed at %s; om add --from brings a new one in.\033[0m", name, s.URL)
			s.ComposeSHA = sha
		}
	}
	a.p("  ↻ %s: %s → %s", name, s.Commit[:min(12, len(s.Commit))], commit[:min(12, len(commit))])
	s.Commit = commit
	return writeSource(dir, s)
}
