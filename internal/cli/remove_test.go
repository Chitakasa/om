package cli

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

// --volumes names what it deletes; a no deletes nothing, and a failed delete keeps the service.
func TestRemoveWithVolumes(t *testing.T) {
	for name, c := range map[string]struct {
		yes      bool
		downCode int
		kept     bool
	}{"declined": {false, 0, true}, "confirmed": {true, 0, false}, "volume in use": {true, 1, true}} {
		a := sandboxApp(t)
		root := t.TempDir()
		dir := filepath.Join(root, "services", "media")
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("services:\n  media:\n    image: x\n"), 0o644)
		os.MkdirAll(filepath.Join(root, ".om"), 0o755)
		os.WriteFile(filepath.Join(root, ".om", "config.json"), []byte(`{"workspace_id":"ws"}`), 0o644)
		a.Run = func([]string) state.Result { return state.Result{Code: 1} }
		a.Eng.Run = a.Run
		var out bytes.Buffer
		deleted, answer := false, "n\n"
		if c.yes {
			answer = "y\n"
		}
		a.Out, a.Interactive, a.In = &out, true, bufio.NewReader(strings.NewReader(answer))
		a.RunIn = func(cmd []string, _ string, _ []string) state.Result {
			line := strings.Join(cmd, " ")
			if strings.Contains(line, "config --volumes") {
				return state.Result{Stdout: "media-data\n"}
			}
			if strings.Contains(line, "down --volumes") {
				deleted = true
				return state.Result{Code: c.downCode}
			}
			return state.Result{}
		}
		a.cmdRemove(root, Namespace{"service": "media", "volumes": true})
		_, err := os.Stat(dir)
		if (err == nil) != c.kept || deleted != c.yes || !strings.Contains(out.String(), "media-data") {
			t.Errorf("%s: kept %v, deleted %v, said %q", name, err == nil, deleted, out.String())
		}
	}
}

// A deleted folder's containers are found by compose's label and removed on a yes; none is the usual error.
func TestRemoveAfterTheFolderIsGone(t *testing.T) {
	for name, left := range map[string]string{"left running": "ws_media", "nothing left": ""} {
		a := sandboxApp(t)
		root := t.TempDir()
		os.MkdirAll(filepath.Join(root, ".om"), 0o755)
		os.WriteFile(filepath.Join(root, ".om", "config.json"), []byte(`{"workspace_id":"ws"}`), 0o644)
		var ran []string
		a.Run = func(cmd []string) state.Result {
			line := strings.Join(cmd, " ")
			ran = append(ran, line)
			switch {
			case strings.Contains(line, "working_dir="+filepath.Join(root, "services", "media")):
				return state.Result{Stdout: left}
			case strings.Contains(line, " inspect "):
				return state.Result{Stdout: "ws_media-data "}
			}
			return state.Result{}
		}
		a.Eng.Run = a.Run
		a.Out, a.Interactive, a.In = &bytes.Buffer{}, true, bufio.NewReader(strings.NewReader("y\n"))
		err := a.cmdRemove(root, Namespace{"service": "media", "volumes": true})
		all := strings.Join(ran, "\n")
		removed := strings.Contains(all, "rm --force ws_media") && strings.Contains(all, "volume rm ws_media-data")
		if (left != "") != removed || (left == "") != (err != nil) {
			t.Errorf("%s: %v\n%s", name, err, all)
		}
	}
}
