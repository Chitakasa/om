package cli

import (
	"bufio"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

func TestDataFoldersAServiceCannotWrite(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ownership does not reach containers there")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "services", "app")
	for _, d := range []string{"data", "src", "root"} {
		os.MkdirAll(filepath.Join(dir, d), 0o755)
	}
	bind := func(p string) any { return map[string]any{"type": "bind", "source": p} }
	configs := map[string]map[string]any{dir: {"services": map[string]any{"app": map[string]any{"image": "img", "volumes": []any{
		bind(filepath.Join(dir, "data")), bind(filepath.Join(dir, "src")), bind(filepath.Join(dir, "root")), bind(dir),
		map[string]any{"type": "bind", "source": filepath.Join(dir, "data"), "read_only": true},
	}}}}}
	for answer, fixed := range map[string]bool{"y\n": true, "n\n": false} {
		a := sandboxApp(t)
		var out bytes.Buffer
		a.Out, a.Interactive, a.In = &out, true, bufio.NewReader(strings.NewReader(answer))
		var ran []string
		a.Run = func(c []string) state.Result {
			line := strings.Join(c, " ")
			switch {
			case strings.Contains(line, "image inspect"):
				return state.Result{Stdout: "app\n"}
			case strings.Contains(line, "--entrypoint id"):
				return state.Result{Stdout: "uid=1000(app) gid=1000(app) groups=1000(app)\n"}
			case strings.Contains(line, "ls-files"):
				if strings.HasSuffix(line, "src") {
					return state.Result{Stdout: "services/app/src/main.js\n"}
				}
				return state.Result{}
			}
			ran = append(ran, line)
			return state.Result{}
		}
		var composed []string
		a.RunIn = func(c []string, _ string, _ []string) state.Result {
			composed = append(composed, strings.Join(c, " "))
			return state.Result{}
		}
		owner := func(p string) (uint32, fs.FileMode, bool) {
			if filepath.Base(p) == "root" {
				return 0, 0o755, true
			}
			return 1001, 0o755, true
		}
		a.judgeDataFolders("podman", root, configs, nil, 1001, "me", owner, func(uid uint32) bool { return uid == 1001 })
		text := out.String()
		if !strings.Contains(text, "sudo chown -R me: '"+filepath.Join(dir, "root")+"'") || !strings.Contains(text, "unshare chown -R 1000:1000") {
			t.Errorf("another account's folder:\n%s", text)
		}
		if strings.Contains(text, filepath.Join(dir, "src")) {
			t.Errorf("source code was offered:\n%s", text)
		}
		chown := "podman unshare chown -R 1000:1000 " + filepath.Join(dir, "data")
		if got := strings.Join(ran, ";"); (got == chown) != fixed || (len(composed) == 1) != fixed {
			t.Errorf("%q: ran %q, composed %v\n%s", answer, got, composed, text)
		}
	}
}
