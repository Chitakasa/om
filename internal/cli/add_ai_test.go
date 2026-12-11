package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/scaffold"
	"github.com/Chitakasa/om/internal/state"
)

func TestTheRulesHoldTheTemplateOmWrites(t *testing.T) {
	b, err := os.ReadFile("../../docs/COMPOSE-RULES.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "```yaml\n"+scaffold.AITemplate()+"```\n") {
		t.Fatalf("docs/COMPOSE-RULES.md must hold scaffold.AITemplate() verbatim in a yaml block:\n%s", scaffold.AITemplate())
	}
	tpl := scaffold.AITemplate()
	for _, g := range append(append([]scaffold.LabelGroup{}, scaffold.LabelMenu...), scaffold.MoreLabels...) {
		for _, l := range g.Items {
			if !strings.Contains(tpl, `# - "`+l.Name+"=") {
				t.Errorf("the template does not offer %s", l.Name)
			}
		}
	}
	// the same label form as `om add`, so a line uncommented by hand fits either file
	if !strings.Contains(tpl, scaffold.MenuText("      ")[:60]) || strings.Contains(tpl, "container_name") || strings.Contains(tpl, "\n    networks:") {
		t.Fatalf("the template drifted from the scaffold's form:\n%s", tpl)
	}
}

func TestTheComposeFileIsFoundInAChatAnswer(t *testing.T) {
	file := "services:\n  app:\n    image: x\n"
	for name, c := range map[string]struct{ in, want string }{
		"fenced":             {"Here it is:\n\n```yaml\n" + file + "```\nThen run it.", file},
		"windows and nbsp":   {"```yml\r\nservices:\r\n  app:\r\n\u00a0   image: x\r\n```", file},
		"command first":      {"```sh\nom add app\n```\n```yaml\n" + file + "```", file},
		"no closing fence":   {"```yaml\n" + file, file},
		"the file itself":    {file, file},
		"nothing":            {"Sure! What app do you mean?", ""},
		"fenced, no compose": {"```sh\nls\n```\nservices: is a key", ""},
	} {
		if got := extractCompose(c.in); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestTheRequestNamesTheAppAndPointsAtTheRules(t *testing.T) {
	r := aiRequest("https://rules", "photos")
	if !strings.Contains(r, "template to fill in: https://rules\n") || !strings.HasSuffix(r, "Its name in om: photos\n\n"+aboutPlaceholder+"\n") {
		t.Fatalf("%q", r)
	}
	fix := aiFixRequest("https://rules", "services: {}\n", []string{"app: privileged"})
	for _, want := range []string{"would not take", "- app: privileged", "```yaml\nservices: {}\n```", "(https://rules)"} {
		if !strings.Contains(fix, want) {
			t.Errorf("fix request lacks %q:\n%s", want, fix)
		}
	}
}

func TestTheAIPathPrintsTheRequestAndLaterTakesTheFile(t *testing.T) {
	a, out, root := addTest(t, "")
	a.Interactive, a.D.Home = false, "../.."
	// first the request; then the AI's answer as a file, refused while om would refuse it
	if err := a.cmdAdd(root, Namespace{"name": "photos", "ai": true}); err != nil {
		t.Fatal(err)
	}
	wantIn(t, out.String(), "Write a compose.yml for om", "Its name in om: photos")
	answer := filepath.Join(t.TempDir(), "answer.md")
	os.WriteFile(answer, []byte("Sure:\n```yaml\nservices:\n  app:\n    image: docker.io/x/app:1.0\n    privileged: true\n```\n"), 0o644)
	a.RunIn = func(cmd []string, dir string, env []string) state.Result {
		if len(cmd) > 2 && cmd[len(cmd)-2] == "--format" || strings.Contains(strings.Join(cmd, " "), "config") {
			return state.Result{Stdout: `{"services":{"app":{"image":"docker.io/x/app:1.0","privileged":true}}}`}
		}
		return state.Result{Code: 127}
	}
	out.Reset()
	if err := a.cmdAdd(root, Namespace{"name": "photos", "ai": true, "from": answer, "yes": true}); err == nil {
		t.Fatalf("a privileged answer was kept:\n%s", out)
	}
	wantIn(t, out.String(), "Nothing was added", "om would not take the compose.yml you wrote")
	if _, err := os.Stat(filepath.Join(root, "services", "photos")); err == nil {
		t.Fatal("the refused answer was left in services/")
	}
}

// aiApp is an importApp with a fake Wayland clipboard that records every copy.
func aiApp(t *testing.T, script string, configs ...string) (*App, *bytes.Buffer, string, *[]string) {
	t.Helper()
	a, out, root := importApp(t, script, configs[0])
	a.D.Home = "../.."
	n := 0
	a.RunIn = func(cmd []string, dir string, env []string) state.Result {
		if len(cmd) > 3 && cmd[1] == "compose" && cmd[len(cmd)-3] == "config" {
			b, _ := os.ReadFile(cmd[3])
			if strings.Contains(string(b), "WORKSPACE_NET") {
				return state.Result{Stdout: afterEdit(configs[min(n, len(configs)-1)], filepath.Base(filepath.Dir(cmd[3])))}
			}
			n++
			return state.Result{Stdout: configs[min(n-1, len(configs)-1)]}
		}
		return state.Result{Code: 127}
	}
	copied := new([]string)
	a.GOOS = "linux"
	a.Getenv = func(k string) string {
		if k == "WAYLAND_DISPLAY" {
			return "wayland-1"
		}
		if k == "DISPLAY" {
			return ""
		}
		return os.Getenv(k)
	}
	a.LookPath = func(n string) (string, error) { return "/usr/bin/" + n, nil }
	a.Feed = func(cmd []string, in string) int { *copied = append(*copied, in); return 0 }
	return a, out, root, copied
}

func TestTheRulesLinkIsThisBuildsCommit(t *testing.T) {
	a, _, _ := wizardApp(t, "")
	for build, ref := range map[string]string{"b7fa808": "b7fa808", "b7fa808+changes": "main", "": "main", "nothex!": "main"} {
		a.Build = build
		if got := a.rulesURL(); got != "https://raw.githubusercontent.com/Chitakasa/om/"+ref+"/docs/COMPOSE-RULES.md" {
			t.Errorf("%q: %s", build, got)
		}
	}
}

func TestTheAILoopCopiesAsksForTheFileAndAsksForAFix(t *testing.T) {
	file := filepath.Join(t.TempDir(), "compose.yml")
	os.WriteFile(file, []byte("services:\n  app:\n    image: docker.io/x/app:1.0\n    privileged: true\n    expose:\n      - \"8080\"\n"), 0o644)
	bad := `{"services":{"app":{"image":"w","privileged":true,"expose":["8080"]}}}`
	// Enter too early, a file that is not there, the AI's file (refused: the fix request is copied), then the input ends
	a, out, root, copied := aiApp(t, "\n/nonexistent\n"+file+"\n", bad)
	a.Build = "b7fa808"
	err := a.cmdAddAI(root, "ws", Namespace{}, scaffold.AddArgs{Name: "photos"})
	if e, ok := err.(*ExitError); !ok || e.Code != 1 {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if len(*copied) != 2 {
		t.Fatalf("copied %d times\n%s", len(*copied), out.String())
	}
	if (*copied)[0] != aiRequest(a.rulesURL(), "photos") {
		t.Errorf("the request:\n%s", (*copied)[0])
	}
	if fix := (*copied)[1]; !strings.Contains(fix, "privileged") || !strings.Contains(fix, "image: docker.io/x/app:1.0") || !strings.Contains(fix, "/b7fa808/docs/COMPOSE-RULES.md") {
		t.Errorf("the fix request:\n%s", fix)
	}
	for _, want := range []string{"Request copied", "Path of that compose.yml", "Type the path of the file", "om cannot read it", "om start would refuse this", "Cancelled: nothing was added."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Count(out.String(), "First read its rules") != 1 || strings.Contains(out.String(), "Your file was") || strings.Contains(out.String(), "What next?") {
		t.Errorf("the first request is not shown, the long fix request is, or a refused file still gets a menu:\n%s", out)
	}
	if _, e := os.Stat(filepath.Join(root, "services", "photos")); e == nil {
		t.Error("a cancelled import left its folder")
	}
}

func TestWithoutAClipboardTheRequestIsPrintedAndWithoutATerminalOnlyPrinted(t *testing.T) {
	a, out, root := wizardApp(t, "")
	a.LookPath = func(string) (string, error) { return "", errors.New("none") }
	a.handOver("REQUEST", "Then.", false)
	if s := out.String(); !strings.Contains(s, "REQUEST") || strings.Contains(s, "]52;") || !strings.Contains(s, "copy the text between the lines. Then.") {
		t.Fatalf("%q", s)
	}
	var term bytes.Buffer
	a.Out = &term // a terminal: om also asks it to copy the text
	a.handOver("REQUEST", "Then.", false)
	if !strings.Contains(term.String(), "\033]52;c;UkVRVUVTVA==\a") {
		t.Fatalf("%q", term.String())
	}
	b, bout, _ := wizardApp(t, "")
	b.D.Home, b.Interactive = "../..", false
	if err := b.cmdAddAI(root, "ws", Namespace{}, scaffold.AddArgs{Name: "photos"}); err != nil {
		t.Fatal(err)
	}
	if s := bout.String(); !strings.HasPrefix(s, "Write a compose.yml for om. First read its rules") || !strings.HasSuffix(s, aboutPlaceholder+"\n") {
		t.Fatalf("%s", s)
	}
	if err := b.cmdAddAI(root, "ws", Namespace{}, scaffold.AddArgs{}); err == nil {
		t.Fatal("no name and no terminal was accepted")
	}
}

func TestAIIsNotMixedWithOtherSources(t *testing.T) {
	a, _, root := wizardApp(t, "")
	os.MkdirAll(filepath.Join(root, ".om"), 0o755)
	os.WriteFile(filepath.Join(root, ".om", "config.json"), []byte(`{"workspace_id":"ws"}`), 0o644)
	err := a.cmdAdd(root, Namespace{"name": "x", "ai": true, "run": "docker run nginx"})
	if err == nil || !strings.Contains(err.Error(), "--ai lets a chat AI") {
		t.Fatalf("%v", err)
	}
}

func TestANameAloneOnATerminalOpensTheMenu(t *testing.T) {
	a, out, root := wizardApp(t, "") // the input ends at the first question
	os.MkdirAll(filepath.Join(root, ".om"), 0o755)
	os.WriteFile(filepath.Join(root, ".om", "config.json"), []byte(`{"workspace_id":"ws"}`), 0o644)
	if err := a.cmdAdd(root, Namespace{"name": "x"}); err == nil || !strings.Contains(out.String(), "What are you adding?") {
		t.Fatalf("%v %s", err, out.String())
	}
	if _, err := os.Stat(filepath.Join(root, "services", "x")); err == nil {
		t.Fatal("a cancelled menu wrote the service")
	}
}
