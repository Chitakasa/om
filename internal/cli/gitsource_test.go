package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("file:// repositories with drive letters")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	commitFiles(t, dir, files)
	return dir
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func commitFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for n, s := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, n)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, n), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "x")
}

func TestGitAddressesAreCheckedAndNamed(t *testing.T) {
	for url, name := range map[string]string{"https://codeberg.org/me/My_App.git": "my-app", "git@github.com:me/tool": "tool", "file:///srv/repo/": "repo", "/home/me/x.git": "x"} {
		if err := checkGit(url, ""); err != nil {
			t.Errorf("%s: %v", url, err)
		}
		if got := repoName(url); got != name {
			t.Errorf("%s: name %q, want %q", url, got, name)
		}
	}
	for _, url := range []string{"--upload-pack=touch /tmp/x", "-u", "ext::sh -c id", "http://plain.example/x", "relative/path", "https://a b"} {
		if checkGit(url, "") == nil {
			t.Errorf("address %q accepted", url)
		}
	}
	for _, ref := range []string{"-b", "--x", "a..b", "a b", "a;b"} {
		if checkGit("https://example.org/x", ref) == nil {
			t.Errorf("ref %q accepted", ref)
		}
	}
}

func TestFetchAndPrepareBothKindsOfRepository(t *testing.T) {
	a := sandboxApp(t)
	docker := gitRepo(t, map[string]string{"Dockerfile": "FROM scratch\nEXPOSE 8080\n", "main.go": "package main\n"})
	tmp, commit, err := a.gitFetch("file://"+docker, "main")
	if err != nil || len(commit) != 40 {
		t.Fatalf("%v %q", err, commit)
	}
	defer os.RemoveAll(tmp)
	if _, err := os.Stat(filepath.Join(tmp, "src", ".git")); !os.IsNotExist(err) {
		t.Error("the copy keeps no .git")
	}
	from, rec, err := prepareGitSource(tmp, "app", 0)
	b, _ := os.ReadFile(filepath.Join(from, "compose.yml"))
	if err != nil || from != tmp || rec.Path != "src" || !strings.Contains(string(b), "build: ./src") || !strings.Contains(string(b), `- "8080"`) {
		t.Errorf("Dockerfile repository: %v %q %+v\n%s", err, from, rec, b)
	}
	noExpose := gitRepo(t, map[string]string{"Containerfile": "FROM scratch\n"})
	tmp2, _, _ := a.gitFetch(noExpose, "")
	defer os.RemoveAll(tmp2)
	if _, _, err := prepareGitSource(tmp2, "app", 0); err == nil || !strings.Contains(err.Error(), "--port") {
		t.Errorf("no EXPOSE, no --port: %v", err)
	}
	if from, _, err := prepareGitSource(tmp2, "app", 9000); err != nil {
		t.Error(err)
	} else if b, _ := os.ReadFile(filepath.Join(from, "compose.yml")); !strings.Contains(string(b), "dockerfile: Containerfile") {
		t.Errorf("Containerfile: %s", b)
	}
	compose := gitRepo(t, map[string]string{"compose.yml": "services:\n  x:\n    image: docker.io/library/nginx:1.27\n"})
	tmp3, _, _ := a.gitFetch(compose, "")
	defer os.RemoveAll(tmp3)
	if from, rec, err := prepareGitSource(tmp3, "x", 0); err != nil || from != filepath.Join(tmp3, "src") || rec.Path != "." || rec.ComposeSHA == "" {
		t.Errorf("compose repository: %v %q %+v", err, from, rec)
	}
	empty := gitRepo(t, map[string]string{"README": "x"})
	tmp4, _, _ := a.gitFetch(empty, "")
	defer os.RemoveAll(tmp4)
	if _, _, err := prepareGitSource(tmp4, "x", 0); err == nil {
		t.Error("a repository with neither")
	}
	if _, _, err := a.gitFetch("file:///nonexistent/repo", ""); err == nil {
		t.Error("a missing repository")
	}
}

func TestUpdateFetchesTheSourceAgain(t *testing.T) {
	a := sandboxApp(t)
	out := &bytes.Buffer{}
	a.Out = out
	// a Dockerfile repository: src/ is replaced whole
	repo := gitRepo(t, map[string]string{"Dockerfile": "FROM scratch\nEXPOSE 80\n", "old.txt": "1"})
	tmp, commit, _ := a.gitFetch(repo, "main")
	defer os.RemoveAll(tmp)
	svc := filepath.Join(t.TempDir(), "app")
	if err := copyTree(filepath.Join(tmp, "src"), filepath.Join(svc, "src")); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(svc, "compose.yml"), []byte("services: {}\n"), 0o644)
	writeSource(svc, gitSource{URL: repo, Ref: "main", Commit: commit, Path: "src"})
	a.refreshSource(svc, true)
	if out.Len() != 0 {
		t.Errorf("nothing moved, nothing said: %q", out.String())
	}
	os.Remove(filepath.Join(repo, "old.txt"))
	commitFiles(t, repo, map[string]string{"new.txt": "2"})
	a.refreshSource(svc, true)
	if !strings.Contains(out.String(), "app  "+commit[:12]+" → ") {
		t.Errorf("dry: %q", out.String())
	}
	if err := a.refreshSource(svc, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(svc, "src", "new.txt")); err != nil {
		t.Error("the new file arrived")
	}
	if _, err := os.Stat(filepath.Join(svc, "src", "old.txt")); !os.IsNotExist(err) {
		t.Error("the removed file is gone")
	}
	if s, ok := readSource(svc); !ok || s.Commit == commit {
		t.Errorf("record: %+v", s)
	}
	if b, _ := os.ReadFile(filepath.Join(svc, "compose.yml")); string(b) != "services: {}\n" {
		t.Error("om's compose file stays")
	}
	// a compose repository: everything but the edited compose file is replaced; a changed compose file is reported
	repo2 := gitRepo(t, map[string]string{"compose.yml": "services:\n  x: {}\n", "conf/a.conf": "1"})
	tmp2, c2, _ := a.gitFetch(repo2, "")
	defer os.RemoveAll(tmp2)
	svc2 := filepath.Join(t.TempDir(), "x")
	copyTree(filepath.Join(tmp2, "src"), svc2)
	os.WriteFile(filepath.Join(svc2, "compose.yml"), []byte("edited by om\n"), 0o644)
	writeSource(svc2, gitSource{URL: repo2, Commit: c2, Path: ".", ComposeSHA: fileSHA(filepath.Join(tmp2, "src", "compose.yml"))})
	commitFiles(t, repo2, map[string]string{"compose.yml": "services:\n  x: {image: y}\n", "conf/a.conf": "2"})
	out.Reset()
	if err := a.refreshSource(svc2, false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(svc2, "conf", "a.conf")); string(b) != "2" {
		t.Error("the repository's other files are replaced")
	}
	if b, _ := os.ReadFile(filepath.Join(svc2, "compose.yml")); string(b) != "edited by om\n" {
		t.Error("the compose file om edited is kept")
	}
	if !strings.Contains(out.String(), "changed its compose file") {
		t.Errorf("a changed compose file is reported: %q", out.String())
	}
	// no record, or a broken one: nothing happens
	os.WriteFile(filepath.Join(svc2, sourceFile), []byte(`{"url":"--upload-pack=x","path":"."}`), 0o644)
	if _, ok := readSource(svc2); ok {
		t.Error("a record with a bad address is ignored")
	}
}
