package sched

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

func TestSplitUnitExec(t *testing.T) {
	cmd := []string{`C:\om\om.exe`, "schedule", "run", "my script", `a"b`, "50%", "--dir", `/x y/z`}
	if got := splitUnitExec("ExecStart=" + unitExec(cmd)); !reflect.DeepEqual(got, cmd) {
		t.Errorf("round trip: %q", got)
	}
	if got := splitUnitExec(""); len(got) != 0 {
		t.Errorf("empty line: %q", got)
	}
}

// A job the user asked for (om backup schedule, om schedule on) is pointed at the om that is installed now, keeping its
// arguments and its timing, on every OS.
func TestRefreshKeepsTheArgumentsOfScheduledJobs(t *testing.T) {
	newSched := func(goos string, run func([]string) state.Result) (*Sched, *[][]string) {
		var calls [][]string
		s := &Sched{OS: goos, Home: t.TempDir(), OMHome: "/opt/om", OMCmd: []string{"/new/om"}, Out: &bytes.Buffer{},
			LookPath: func(n string) (string, error) { return "/usr/bin/" + n, nil }}
		s.Run = func(c []string) state.Result {
			calls = append(calls, append([]string(nil), c...))
			return run(c)
		}
		return s, &calls
	}
	read := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	t.Run("systemd", func(t *testing.T) {
		s, _ := newSched("linux", func([]string) state.Result { return state.Result{} })
		d := s.systemdUserDir()
		unit := func(exe string) string {
			return "[Unit]\nDescription=x\n\n[Service]\nType=oneshot\nEnvironment=\"OM_HOME=/opt/om\"\nExecStart=" +
				unitExec([]string{exe, "schedule", "run", "apply updates", "--dir", "/ws", "--terminal", "auto"}) + "\n"
		}
		write(filepath.Join(d, "om-run-ws-apply.service"), unit("/old/place/om"))
		write(filepath.Join(d, "om-run-ws-apply.timer"), "[Timer]\nOnCalendar=*-*-* 17:00:00\nPersistent=true\n")
		write(filepath.Join(d, "om-backup.service"), "[Service]\nEnvironment=\"OM_HOME=/opt/om\"\nExecStart=\"/old/om\" \"backup\" \"now\" \"--all\" \"--scheduled\"\n")
		// a unit that is not om's own is left alone, even if it is called om-something
		write(filepath.Join(d, "om-other.service"), "[Service]\nExecStart=\"/usr/bin/other\" \"x\"\n")
		got := s.Refresh()
		if !reflect.DeepEqual(got, []string{"run-ws-apply", "backup"}) && !reflect.DeepEqual(got, []string{"backup", "run-ws-apply"}) {
			t.Fatalf("changed %v", got)
		}
		if u := read(filepath.Join(d, "om-run-ws-apply.service")); !strings.Contains(u, "ExecStart="+unitExec([]string{"/new/om", "schedule", "run", "apply updates", "--dir", "/ws", "--terminal", "auto"})+"\n") {
			t.Errorf("run unit:\n%s", u)
		}
		if u := read(filepath.Join(d, "om-backup.service")); !strings.Contains(u, `ExecStart="/new/om" "backup" "now" "--all" "--scheduled"`) {
			t.Errorf("backup unit:\n%s", u)
		}
		if read(filepath.Join(d, "om-run-ws-apply.timer")) != "[Timer]\nOnCalendar=*-*-* 17:00:00\nPersistent=true\n" {
			t.Error("the timer changed")
		}
		if read(filepath.Join(d, "om-other.service")) != "[Service]\nExecStart=\"/usr/bin/other\" \"x\"\n" {
			t.Error("a unit that is not om's was rewritten")
		}
		if again := s.Refresh(); len(again) != 0 {
			t.Errorf("second pass changed %v", again)
		}
	})

	t.Run("launchd", func(t *testing.T) {
		s, calls := newSched("darwin", func([]string) state.Result { return state.Result{} })
		plist := s.launchdPlist("run-ws-apply")
		write(plist, "<plist><dict><key>Label</key><string>dev.om.run-ws-apply</string><key>ProgramArguments</key><array><string>/old/om</string><string>schedule</string><string>run</string><string>a&amp;b</string></array>"+
			"<key>EnvironmentVariables</key><dict><key>OM_HOME</key><string>/opt/om</string></dict><key>StartCalendarInterval</key><dict><key>Hour</key><integer>17</integer></dict></dict></plist>")
		write(s.launchdPlist("unrelated"), "<plist><dict><key>ProgramArguments</key><array><string>/bin/echo</string><string>x</string></array></dict></plist>")
		if got := s.Refresh(); !reflect.DeepEqual(got, []string{"run-ws-apply"}) {
			t.Fatalf("changed %v", got)
		}
		p := read(plist)
		if !strings.Contains(p, "<array><string>/new/om</string><string>schedule</string><string>run</string><string>a&amp;b</string></array>") || !strings.Contains(p, "<key>Hour</key><integer>17</integer>") {
			t.Errorf("plist:\n%s", p)
		}
		if len(*calls) != 2 || (*calls)[0][1] != "unload" || (*calls)[1][1] != "load" {
			t.Errorf("calls %v", *calls)
		}
		if !strings.Contains(read(s.launchdPlist("unrelated")), "/bin/echo") {
			t.Error("a plist that is not om's was rewritten")
		}
		if again := s.Refresh(); len(again) != 0 {
			t.Errorf("second pass changed %v", again)
		}
	})

	t.Run("schtasks", func(t *testing.T) {
		cmdline := `"C:\old\om.exe" "schedule" "run" "apply" "--dir" "C:\ws"`
		s, calls := newSched("windows", func(c []string) state.Result {
			k := strings.Join(c, " ")
			switch {
			case strings.Contains(k, "/FO CSV"):
				return state.Result{Stdout: "\"\\om-run-ws-apply\",\"N/A\",\"Ready\"\r\n\"\\Other task\",\"N/A\",\"Ready\"\r\n\"\\om-autosync\",\"N/A\",\"Ready\"\r\n"}
			case strings.Contains(k, "/TN om-run-ws-apply /V"):
				return state.Result{Stdout: "TaskName: \\om-run-ws-apply\nTask To Run:   " + cmdline + "\n"}
			case strings.Contains(k, "/V"):
				return state.Result{Code: 1} // autosync and heal are not installed
			}
			return state.Result{}
		})
		s.OMCmd = []string{`C:\new\om.exe`}
		got := s.Refresh()
		if !reflect.DeepEqual(got, []string{"run-ws-apply"}) {
			t.Fatalf("changed %v (calls %v)", got, *calls)
		}
		var change []string
		for _, c := range *calls {
			if len(c) > 1 && c[1] == "/Change" {
				change = c
			}
		}
		want := []string{"schtasks", "/Change", "/TN", "om-run-ws-apply", "/TR", `"C:\new\om.exe" "schedule" "run" "apply" "--dir" "C:\ws"`}
		if !reflect.DeepEqual(change, want) {
			t.Errorf("change = %q, want %q", change, want)
		}
		cmdline = `"C:\new\om.exe" "schedule" "run" "apply" "--dir" "C:\ws"`
		if again := s.Refresh(); len(again) != 0 {
			t.Errorf("second pass changed %v", again)
		}
	})
}
