package sched

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/state"
)

func TestParseCalendarWords(t *testing.T) {
	for in, want := range map[string]string{"mon": "mon", "Monday": "mon", " SUN ": "sun", "thu": "thu", "thurs": "thu"} {
		if got, ok := ParseWeekday(in); !ok || got != want {
			t.Errorf("ParseWeekday(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "mo", "funday", "1"} {
		if _, ok := ParseWeekday(in); ok {
			t.Errorf("ParseWeekday(%q) accepted", in)
		}
	}
	for in, want := range map[string]int{"1": 1, "03": 3, "mar": 3, "March": 3, "DEC": 12, "sept": 9} {
		if got, ok := ParseMonth(in); !ok || got != want {
			t.Errorf("ParseMonth(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "0", "13", "ma", "foo"} {
		if _, ok := ParseMonth(in); ok {
			t.Errorf("ParseMonth(%q) accepted", in)
		}
	}
	for in, want := range map[string][2]int{"03:00": {3, 0}, "3:05": {3, 5}, "23:59": {23, 59}, "00:00": {0, 0}} {
		if h, m, ok := ParseClock(in); !ok || h != want[0] || m != want[1] {
			t.Errorf("ParseClock(%q) = %d:%d, %v", in, h, m, ok)
		}
	}
	for _, in := range []string{"", "3", "24:00", "12:60", "12:5", "ab:cd", "-1:00"} {
		if _, _, ok := ParseClock(in); ok {
			t.Errorf("ParseClock(%q) accepted", in)
		}
	}
}

func TestCalendarValidate(t *testing.T) {
	good := []Calendar{{Hour: 3}, {Weekday: "mon", Hour: 3}, {Day: 31, Hour: 1}, {Month: 2, Day: 29}, {Month: 12, Day: 31, Hour: 23, Minute: 59}}
	for _, c := range good {
		if err := c.Validate(); err != nil {
			t.Errorf("%+v: %v", c, err)
		}
	}
	bad := []Calendar{{Hour: 24}, {Minute: 60}, {Weekday: "mon", Day: 1}, {Weekday: "xyz"}, {Day: 32}, {Month: 13, Day: 1}, {Month: 3},
		{Month: 2, Day: 30}, {Month: 4, Day: 31}}
	for _, c := range bad {
		if err := c.Validate(); err == nil {
			t.Errorf("%+v accepted", c)
		}
	}
}

func TestCalendarRenderings(t *testing.T) {
	cases := []struct {
		c                          Calendar
		systemd, launchd, schtasks string
		cron                       string
	}{
		{Calendar{Hour: 3}, "*-*-* 03:00:00", "<key>Hour</key><integer>3</integer><key>Minute</key><integer>0</integer>", "/SC DAILY /ST 03:00", "0 3 * * * om"},
		{Calendar{Weekday: "mon", Hour: 3, Minute: 30}, "Mon *-*-* 03:30:00", "<key>Weekday</key><integer>1</integer><key>Hour</key><integer>3</integer><key>Minute</key><integer>30</integer>", "/SC WEEKLY /D MON /ST 03:30", "30 3 * * 1 om"},
		{Calendar{Weekday: "sun", Hour: 22}, "Sun *-*-* 22:00:00", "<key>Weekday</key><integer>0</integer><key>Hour</key><integer>22</integer><key>Minute</key><integer>0</integer>", "/SC WEEKLY /D SUN /ST 22:00", "0 22 * * 0 om"},
		{Calendar{Day: 15, Hour: 3}, "*-*-15 03:00:00", "<key>Day</key><integer>15</integer><key>Hour</key><integer>3</integer><key>Minute</key><integer>0</integer>", "/SC MONTHLY /D 15 /ST 03:00", "0 3 15 * * om"},
		{Calendar{Month: 3, Day: 15, Hour: 3}, "*-03-15 03:00:00", "<key>Month</key><integer>3</integer><key>Day</key><integer>15</integer><key>Hour</key><integer>3</integer><key>Minute</key><integer>0</integer>", "/SC MONTHLY /M MAR /D 15 /ST 03:00", "0 3 15 3 * om"},
	}
	for _, tc := range cases {
		if got := tc.c.OnCalendar(); got != tc.systemd {
			t.Errorf("%+v OnCalendar = %q, want %q", tc.c, got, tc.systemd)
		}
		if got := tc.c.launchdKeys(); got != tc.launchd {
			t.Errorf("%+v launchdKeys = %q, want %q", tc.c, got, tc.launchd)
		}
		if got := strings.Join(tc.c.schtasksArgs(), " "); got != tc.schtasks {
			t.Errorf("%+v schtasks = %q, want %q", tc.c, got, tc.schtasks)
		}
		if got := tc.c.cronLine([]string{"om"}); got != tc.cron {
			t.Errorf("%+v cron = %q, want %q", tc.c, got, tc.cron)
		}
	}
}

func TestScheduleCalendar(t *testing.T) {
	newSched := func(goos string, systemctl bool) (*Sched, *[][]string, *bytes.Buffer) {
		var calls [][]string
		var out bytes.Buffer
		s := &Sched{OS: goos, Home: t.TempDir(), OMHome: "/opt/om", OMCmd: []string{"/usr/local/bin/om"}, Out: &out,
			LookPath: func(n string) (string, error) {
				if n == "systemctl" && !systemctl {
					return "", os.ErrNotExist
				}
				return "/usr/bin/" + n, nil
			},
			Run: func(cmd []string) state.Result {
				calls = append(calls, append([]string(nil), cmd...))
				return state.Result{}
			}}
		return s, &calls, &out
	}
	args := []string{"backup", "now", "--all", "--scheduled"}
	cal := Calendar{Weekday: "mon", Hour: 3, Minute: 30}

	t.Run("systemd", func(t *testing.T) {
		s, calls, _ := newSched("linux", true)
		if ok, err := s.ScheduleCalendar("backup", args, cal, "om scheduled backups"); !ok || err != nil {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		timer, _ := os.ReadFile(filepath.Join(s.Home, ".config", "systemd", "user", "om-backup.timer"))
		for _, want := range []string{"OnCalendar=Mon *-*-* 03:30:00\n", "Persistent=true\n", "WantedBy=timers.target\n"} {
			if !strings.Contains(string(timer), want) {
				t.Errorf("timer lacks %q:\n%s", want, timer)
			}
		}
		if strings.Contains(string(timer), "OnBootSec") || strings.Contains(string(timer), "OnUnitActiveSec") {
			t.Errorf("a calendar timer must not also run by interval or at boot:\n%s", timer)
		}
		svc, _ := os.ReadFile(filepath.Join(s.Home, ".config", "systemd", "user", "om-backup.service"))
		if !strings.Contains(string(svc), `ExecStart="/usr/local/bin/om" "backup" "now" "--all" "--scheduled"`) || !strings.Contains(string(svc), "KillMode=process") {
			t.Errorf("service:\n%s", svc)
		}
		got := ""
		for _, c := range *calls {
			got += strings.Join(c, " ") + "\n"
		}
		for _, want := range []string{"systemctl --user daemon-reload", "systemctl --user enable --now om-backup.timer", "systemctl --user restart om-backup.timer"} {
			if !strings.Contains(got, want) {
				t.Errorf("no call %q in:\n%s", want, got)
			}
		}
	})
	t.Run("launchd", func(t *testing.T) {
		s, _, _ := newSched("darwin", false)
		if ok, err := s.ScheduleCalendar("backup", args, cal, "x"); !ok || err != nil {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		b, _ := os.ReadFile(filepath.Join(s.Home, "Library", "LaunchAgents", "dev.om.backup.plist"))
		if !strings.Contains(string(b), "<key>StartCalendarInterval</key><dict><key>Weekday</key><integer>1</integer>") ||
			strings.Contains(string(b), "StartInterval") || strings.Contains(string(b), "RunAtLoad") {
			t.Errorf("plist:\n%s", b)
		}
	})
	t.Run("schtasks", func(t *testing.T) {
		s, calls, _ := newSched("windows", false)
		if ok, err := s.ScheduleCalendar("backup", args, cal, "x"); !ok || err != nil {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		want := `schtasks /Create /F /SC WEEKLY /D MON /ST 03:30 /TN om-backup /TR "/usr/local/bin/om" "backup" "now" "--all" "--scheduled"`
		if len(*calls) != 1 || strings.Join((*calls)[0], " ") != want {
			t.Errorf("calls = %v, want %q", *calls, want)
		}
	})
	t.Run("no scheduler prints a crontab line", func(t *testing.T) {
		s, _, out := newSched("linux", false)
		if ok, _ := s.ScheduleCalendar("backup", args, Calendar{Day: 1, Hour: 3}, "x"); ok {
			t.Fatal("reported success")
		}
		if !strings.Contains(out.String(), "0 3 1 * * /usr/local/bin/om backup now --all --scheduled") {
			t.Errorf("output: %s", out.String())
		}
	})
	t.Run("an invalid time is refused before anything is written", func(t *testing.T) {
		s, calls, _ := newSched("linux", true)
		if _, err := s.ScheduleCalendar("backup", args, Calendar{Month: 2, Day: 30}, "x"); err == nil {
			t.Fatal("accepted Feb 30")
		}
		if len(*calls) != 0 {
			t.Errorf("ran %v", *calls)
		}
	})
}
