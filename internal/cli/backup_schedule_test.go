package cli

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"

	"github.com/Chitakasa/om/internal/sched"
	"github.com/Chitakasa/om/internal/state"
)

func TestBackupCalendar(t *testing.T) {
	ns := func(kv ...any) Namespace {
		n := Namespace{}
		for i := 0; i < len(kv); i += 2 {
			n[kv[i].(string)] = kv[i+1]
		}
		return n
	}
	ok := []struct {
		kind  string
		ns    Namespace
		fixed bool
		cal   sched.Calendar
		words string
	}{
		{"daily", ns(), false, sched.Calendar{}, ""},
		{"weekly", ns(), false, sched.Calendar{}, ""},
		{"daily", ns("at", "04:15"), true, sched.Calendar{Hour: 4, Minute: 15}, "every day at 04:15"},
		{"weekly", ns("at", "05:00"), true, sched.Calendar{Weekday: "mon", Hour: 5}, "every mon at 05:00"},
		{"weekly", ns("day", "Friday", "at", "22:30"), true, sched.Calendar{Weekday: "fri", Hour: 22, Minute: 30}, "every fri at 22:30"},
		{"weekly", ns("day", "sun"), true, sched.Calendar{Weekday: "sun", Hour: 3}, "every sun at 03:00"},
		{"monthly", ns(), true, sched.Calendar{Day: 1, Hour: 3}, "on day 1 of every month at 03:00 (months without that day are skipped)"},
		{"monthly", ns("day", "15", "at", "2:00"), true, sched.Calendar{Day: 15, Hour: 2}, "on day 15 of every month at 02:00 (months without that day are skipped)"},
		{"yearly", ns(), true, sched.Calendar{Month: 1, Day: 1, Hour: 3}, "every year on day 1 of month 1 at 03:00"},
		{"yearly", ns("month", "mar", "day", "15", "at", "09:00"), true, sched.Calendar{Month: 3, Day: 15, Hour: 9}, "every year on day 15 of month 3 at 09:00"},
		{"yearly", ns("month", "12", "day", "31", "every", 3), true, sched.Calendar{Month: 12, Day: 31, Hour: 3}, "every 3 years on day 31 of month 12 at 03:00"},
	}
	for _, c := range ok {
		cal, words, fixed, err := backupCalendar(c.kind, c.ns)
		if err != nil || fixed != c.fixed || cal != c.cal || words != c.words {
			t.Errorf("%s %v: got %+v %q fixed=%v err=%v; want %+v %q fixed=%v", c.kind, c.ns, cal, words, fixed, err, c.cal, c.words, c.fixed)
		}
	}
	bad := []struct {
		kind string
		ns   Namespace
	}{
		{"daily", ns("day", "mon")},
		{"weekly", ns("month", "3")},
		{"monthly", ns("month", "3")},
		{"monthly", ns("every", 2)},
		{"weekly", ns("every", 2)},
		{"yearly", ns("every", 0)},
		{"weekly", ns("day", "15")},
		{"monthly", ns("day", "0")},
		{"monthly", ns("day", "32")},
		{"monthly", ns("day", "x")},
		{"yearly", ns("month", "13")},
		{"yearly", ns("month", "feb", "day", "30")},
		{"daily", ns("at", "24:00")},
		{"daily", ns("at", "3pm")},
	}
	for _, c := range bad {
		if _, _, _, err := backupCalendar(c.kind, c.ns); err == nil {
			t.Errorf("%s %v accepted", c.kind, c.ns)
		}
	}
}

func TestScheduledBackupEveryNYears(t *testing.T) {
	now := time.Date(2028, 6, 1, 3, 0, 0, 0, time.UTC)
	a := &App{D: state.Dirs{State: t.TempDir()}, Now: func() time.Time { return now }, Out: &bytes.Buffer{}}
	if _, ok := a.lastScheduledBackup(); ok {
		t.Fatal("a stamp before any run")
	}
	a.markScheduledBackup()
	last, ok := a.lastScheduledBackup()
	if !ok || last.Year() != 2028 {
		t.Fatalf("stamp = %v, %v", last, ok)
	}
	if filepath.Dir(a.scheduledBackupStamp()) != a.D.State {
		t.Errorf("the stamp is not in the state folder: %s", a.scheduledBackupStamp())
	}
	// every 2 years from a run in 2028: not due in 2028 or 2029, due from 2030
	for year, due := range map[int]bool{2028: false, 2029: false, 2030: true, 2031: true} {
		if got := scheduledBackupDue(last, time.Date(year, 3, 1, 3, 0, 0, 0, time.UTC), 2); got != due {
			t.Errorf("year %d due = %v, want %v", year, got, due)
		}
	}
	if !scheduledBackupDue(last, time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC), 1) {
		t.Error("every 1 year is due the next year")
	}
}
