package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/scaffold"
	"github.com/Chitakasa/om/internal/state"
)

// wizardApp is an App whose terminal is the script: the state folders are throw-away, nothing touches an engine.
func wizardApp(t *testing.T, script string) (*App, *bytes.Buffer, string) {
	t.Helper()
	t.Setenv("OM_STATE_DIR", t.TempDir())
	t.Setenv("OM_CONFIG_DIR", t.TempDir())
	var out bytes.Buffer
	a := NewApp("test", strings.NewReader(script), &out, &bytes.Buffer{})
	a.Interactive = true
	a.RunIn = func(cmd []string, dir string, env []string) state.Result {
		if len(cmd) > 2 && cmd[1] == "image" && cmd[2] == "inspect" {
			return state.Result{Stdout: "{}"} // an image that declares nothing
		}
		return state.Result{Code: 127}
	}
	return a, &out, t.TempDir()
}

func plan(t *testing.T, args scaffold.AddArgs, root string) (scaffold.Plan, string) {
	t.Helper()
	p, err := scaffold.MakePlan(args, "ws", root, func(s string) bool { _, e := os.Stat(s); return e == nil })
	if err != nil {
		t.Fatal(err)
	}
	return p, scaffold.RenderCompose(p)
}

// addTest is wizardApp in a workspace "ws": `om add` with this terminal script, and what it wrote.
func addTest(t *testing.T, script string) (*App, *bytes.Buffer, string) {
	t.Helper()
	t.Setenv("OM_RUNTIME", "/nonexistent/podman")
	a, out, root := wizardApp(t, script)
	os.MkdirAll(filepath.Join(root, ".om"), 0o755)
	os.WriteFile(filepath.Join(root, ".om", "config.json"), []byte(`{"workspace_id":"ws"}`), 0o644)
	return a, out, root
}

func read(t *testing.T, path ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(path...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func wantIn(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(text, w) {
			t.Errorf("lacks %q:\n%s", w, text)
		}
	}
}

func TestTheQuickPathIsWhatHowNameImagePortAndGo(t *testing.T) {
	// an app, step by step, its name, a web app, an image, its port, go ahead
	a, out, root := addTest(t, "1\n3\nblog\n1\ndocker.io/library/ghost:5\n2368\n1\n")
	if err := a.cmdAdd(root, Namespace{}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wantIn(t, read(t, root, "services", "blog", "compose.yml"), "image: docker.io/library/ghost:5", `- "2368"`, "dashboard.scope=private")
	// each choice says the command it makes, and the summary says the whole line: the next time needs no questions
	wantIn(t, out.String(), "About to run", "The same without questions", "om add blog --port 2368 --image docker.io/library/ghost:5", "Scaffolded service at "+filepath.Join("services", "blog"))
	if strings.Contains(out.String(), "A full app instead?") {
		t.Error("the hint for a typed name is shown after the questions")
	}
}

func TestPressingEnterAfterStepByStepMakesTheNginxExample(t *testing.T) {
	a, out, root := addTest(t, "\n3\n\n\n\n")
	if err := a.cmdAdd(root, Namespace{"name": "demo"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wantIn(t, read(t, root, "services", "demo", "compose.yml"), "docker.io/nginxinc/nginx-unprivileged")
	if strings.Contains(out.String(), "Name (") {
		t.Errorf("asked the name it was given:\n%s", out)
	}
}

func TestCustomisingWritesTheLabelsAndShowsThem(t *testing.T) {
	script := strings.Join([]string{
		"1", "3", "db", "2", "docker.io/library/redis:7", "6379", // an app, step by step: a TCP server
		"2",                  // customise more
		"1", "2", "10.0.0.5", // who can reach it: also the LAN, only from one address
		"2", "3", "*.example.org, API.example.org", // outbound: only these hosts
		"3", "512M", "1.5", // limits
		"4", "3", // updates: automatic
		"5", "2", // logging off
		"6", "🗄", "a cache", "", // card
		"10", // done
		"1",  // go ahead
	}, "\n") + "\n"
	a, out, root := addTest(t, script)
	if err := a.cmdAdd(root, Namespace{}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	text := read(t, root, "services", "db", "compose.yml")
	wantIn(t, text, `"om.tcp=6379"`, `"dashboard.scope=public"`, `"dashboard.web=false"`, `"om.update=auto"`, `"om.net.allow=10.0.0.5"`,
		`"om.mem=512M"`, `"om.cpus=1.5"`, `"om.log=off"`, `"dashboard.icon=🗄"`, `"dashboard.description=a cache"`)
	wantIn(t, out.String(), "om.egress=*.example.org, API.example.org") // the summary shows the label each answer writes
}

func TestBadAnswersAreAskedAgainAndNeverReachTheFile(t *testing.T) {
	script := strings.Join([]string{
		"1", "3", "Bad Name!", "dup", "x", // the name: refused, taken, fine
		"1", "has space", "docker.io/library/nginx:1", "99999", "80", // a web app: a bad image, a bad port
		"2",                                      // customise more
		"2", "3", "not a host", "ok.example.org", // outbound: only these hosts, one bad
		"3", "lots", "256m", "-1", "0.5", // limits: a bad memory and a bad CPU
		"10", "1", // done, go ahead
	}, "\n") + "\n"
	a, out, root := addTest(t, script)
	os.MkdirAll(filepath.Join(root, "services", "dup"), 0o755)
	if err := a.cmdAdd(root, Namespace{}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wantIn(t, read(t, root, "services", "x", "compose.yml"), "image: docker.io/library/nginx:1", `"om.egress=ok.example.org"`, `"om.cpus=0.5"`)
	wantIn(t, out.String(), "lowercase letters, digits and - only", "dup already exists here", "no spaces, quotes", "port number from 1 to 65535", "is not a host name", "number with k, m or g", "number above 0")
}

func TestFlagsAnswerTheirQuestionsAndCancelChangesNothing(t *testing.T) {
	a, out, root := addTest(t, "1\n1\n")
	if err := a.cmdAdd(root, Namespace{"name": "api", "interactive": true, "image": "docker.io/library/nginx:1", "port": 80, "public": true}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wantIn(t, read(t, root, "services", "api", "compose.yml"), "dashboard.scope=public", "image: docker.io/library/nginx:1")
	if strings.Contains(out.String(), "Name (") || strings.Contains(out.String(), "What are you adding?") || strings.Contains(out.String(), "Image (") {
		t.Errorf("asked what the flags already said:\n%s", out)
	}
	for _, script := range []string{"1\n3\napi\n1\ndocker.io/library/nginx:1\n80\n3\n", "1\n3\napi\n"} { // Cancel; the input ends mid-way
		a, out, root = addTest(t, script)
		if err := a.cmdAdd(root, Namespace{}); err == nil || !strings.Contains(out.String(), "Cancelled: nothing was written.") {
			t.Fatalf("%v\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(root, "services")); err == nil {
			t.Fatal("a cancelled add wrote services/")
		}
	}
}

func TestTheImageSuggestsItsPortAndDataFolders(t *testing.T) {
	a, out, root := addTest(t, "1\n3\ndb\n2\ndocker.io/library/postgres:16\n\n\n1\n") // TCP; Enter takes the port and the folders
	a.RunIn = func(cmd []string, dir string, env []string) state.Result {
		return state.Result{Stdout: `{"ExposedPorts":{"5432/tcp":{}},"Volumes":{"/var/lib/postgresql/data":{}},"User":"postgres"}`}
	}
	if err := a.cmdAdd(root, Namespace{}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wantIn(t, read(t, root, "services", "db", "compose.yml"), `- "5432"`, "db-data:/var/lib/postgresql/data", `"om.tcp=5432"`)
}

func TestAnImageNotHereIsOnlyDownloadedWhenYouSayYes(t *testing.T) {
	var pulled bool
	var out *bytes.Buffer
	run := func(cmd []string, dir string, env []string) state.Result {
		if strings.Contains(out.String(), "About to run") {
			return state.Result{Code: 127} // what om add does after the questions (the lock) is not the suggestion
		}
		switch {
		case len(cmd) > 2 && cmd[1] == "image":
			if pulled {
				return state.Result{Stdout: `{"ExposedPorts":{"2368/tcp":{}}}`}
			}
			return state.Result{Code: 125}
		case len(cmd) > 1 && cmd[1] == "pull":
			pulled = true
			return state.Result{}
		}
		return state.Result{Code: 127}
	}
	a, o, root := addTest(t, "1\n3\nblog\n1\ndocker.io/library/ghost:5\nn\n2368\n1\n") // no to the download: no suggestions
	out = o
	a.RunIn = run
	if err := a.cmdAdd(root, Namespace{}); err != nil || pulled {
		t.Fatalf("pulled without being asked: %v %v\n%s", pulled, err, out)
	}
	a, out, root = addTest(t, "1\n3\nblog\n1\ndocker.io/library/ghost:5\ny\n\n1\n")
	a.RunIn = run
	if err := a.cmdAdd(root, Namespace{}); err != nil || !pulled {
		t.Fatalf("%v %v\n%s", pulled, err, out)
	}
	wantIn(t, read(t, root, "services", "blog", "compose.yml"), `- "2368"`)
}

func TestDataSettingsSecretsAndAHealthCheckEndUpInTheCompose(t *testing.T) {
	a, out, root := addTest(t, strings.Join([]string{
		"1", "3", "app", "1", "docker.io/library/ghost:5", "2368",
		"2",                       // customise more
		"7", "/var/lib/ghost", "", // data
		"8", "url=http://x", "DB_PASSWORD=hunter2", "URL=http://x", "", // settings: a bad name and a password are refused
		"db_password=DB_PASSWORD_FILE", "api_token", "", //   secrets
		"9", "3", "ls /data", // health: a command
		"10", // done
		"1",
	}, "\n")+"\n")
	if err := a.cmdAdd(root, Namespace{}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	compose := read(t, root, "services", "app", "compose.yml")
	wantIn(t, compose, "app-data:/var/lib/ghost", `"URL=http://x"`, `"DB_PASSWORD_FILE=/run/secrets/db_password"`,
		"- api_token", "file: ./secrets/db_password", `["CMD-SHELL", "ls /data"]`, "volumes:\n  app-data:")
	if strings.Contains(compose, "hunter2") {
		t.Error("the password reached the compose file")
	}
	wantIn(t, out.String(), "DB_PASSWORD looks like a secret", "om secrets set app/db_password")
}

func TestKeepingDataAndReachingTheInternetNeedsTheWaiverAndSaysSo(t *testing.T) {
	a, out, root := addTest(t, strings.Join([]string{"1", "3", "app", "1", "docker.io/library/ghost:5", "2368", "2", "7", "/data", "", "2", "2", "10", "1"}, "\n")+"\n")
	if err := a.cmdAdd(root, Namespace{}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wantIn(t, read(t, root, "services", "app", "compose.yml"), `"om.policy.allow=egress"`, `"om.egress=learn"`)
	wantIn(t, out.String(), "--label om.policy.allow=egress")
}

func TestAScriptIsAFolderAndNamesWithATemplateEach(t *testing.T) {
	a, out, root := addTest(t, "2\nbackups\nnightly\nweekly\n\n1\nCopies the photos away\n1\n")
	if err := a.cmdAdd(root, Namespace{}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, n := range []string{"nightly", "weekly"} {
		text := read(t, root, "scripts", "backups", n+".sh")
		wantIn(t, text, "#!/usr/bin/env bash\n# Copies the photos away\n", "set -euo pipefail")
		if st, _ := os.Stat(filepath.Join(root, "scripts", "backups", n+".sh")); runtime.GOOS != "windows" && st.Mode()&0o100 == 0 {
			t.Errorf("%s is not executable", n)
		}
	}
	wantIn(t, out.String(), "same as: om add --script", "om add --script nightly --script weekly --folder backups --lang bash --desc 'Copies the photos away'", "om run backups/nightly")
	// the same without questions, in other languages; a name taken in that folder is refused
	b, bout, _ := addTest(t, "")
	b.Interactive = false
	if err := b.cmdAdd(root, Namespace{"script": []string{"tidy"}, "folder": "backups", "lang": "python"}); err != nil {
		t.Fatalf("%v\n%s", err, bout)
	}
	wantIn(t, read(t, root, "scripts", "backups", "tidy.py"), "#!/usr/bin/env python3\n\"\"\"tidy: say what it does", "sys.exit(main())")
	if err := b.cmdAdd(root, Namespace{"script": []string{"nightly"}, "folder": "backups", "lang": "powershell"}); err == nil {
		t.Fatal("a name already in that folder was written again")
	}
	if err := b.cmdAdd(root, Namespace{"script": []string{"x"}, "folder": "../out"}); err == nil {
		t.Fatal("a folder outside scripts/ was accepted")
	}
}

func TestAProjectRunsInAContainerOrOnThisMachine(t *testing.T) {
	// on this machine: its folder, and a start script that runs the command there
	a, out, root := addTest(t, "3\nsite\n2\nnpm run dev\n1\n1\n")
	if err := a.cmdAdd(root, Namespace{}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if st, err := os.Stat(filepath.Join(root, "projects", "site")); err != nil || !st.IsDir() {
		t.Fatal("no projects/site")
	}
	wantIn(t, read(t, root, "scripts", "projects", "site.sh"), `cd "${WORKSPACE_ROOT:?run it with om run}/projects/site"`, "exec npm run dev")
	wantIn(t, out.String(), "om add site --project --start 'npm run dev' --host --lang bash", "om run projects/site")
	// in a container, built from its own Dockerfile
	a, out, root = addTest(t, "3\napi\n1\n2\n9000\n1\n")
	if err := a.cmdAdd(root, Namespace{}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wantIn(t, read(t, root, "projects", "api", "compose.yml"), "    build: .\n", `- "9000"`, "cap_drop:")
	wantIn(t, read(t, root, "projects", "api", "Dockerfile"), "FROM "+scaffold.DockerfileBase, "EXPOSE 9000")
	// in a container, an image you pick with the code mounted
	a, out, root = addTest(t, "3\nweb\n1\n3\ndocker.io/library/node:24-alpine\n3000\nnpm run dev\n1\n")
	if err := a.cmdAdd(root, Namespace{}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wantIn(t, read(t, root, "projects", "web", "compose.yml"), "working_dir: /app", `command: ["sh", "-c", "npm run dev"]`, "- ./:/app:Z")
}

func TestSecretsNameTheirSettingAndHealthHTTPUsesThePort(t *testing.T) {
	a, out, root := addTest(t, "")
	a.Interactive = false
	if err := a.cmdAdd(root, Namespace{"name": "db", "image": "docker.io/library/postgres:16", "port": 5432, "secret": []string{"pw=POSTGRES_PASSWORD_FILE"}, "health": "http"}); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wantIn(t, read(t, root, "services", "db", "compose.yml"), `"POSTGRES_PASSWORD_FILE=/run/secrets/pw"`, "- pw", "http://127.0.0.1:5432/")
}
