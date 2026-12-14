package sched

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// Calendar is a fixed time of day, optionally on a weekday, or on a day of the month, or on a day of one month.
// Month and Day are 0 for "every". Weekday is "" for "any" and cannot be combined with Month or Day.
type Calendar struct {
	Weekday      string // "mon".."sun"
	Month, Day   int    // 1-12, 1-31
	Hour, Minute int
}

var (
	weekdayNames = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}
	monthNames   = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
	monthDays    = []int{31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
)

// ParseWeekday accepts "mon" or "Monday" (any case) and returns the three-letter form.
func ParseWeekday(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, w := range weekdayNames {
		if s == w {
			return w, true
		}
	}
	for _, full := range []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"} {
		if len(s) >= 3 && strings.HasPrefix(full, s) {
			return full[:3], true
		}
	}
	return "", false
}

// ParseMonth accepts 1-12, or a name ("mar", "March").
func ParseMonth(s string) (int, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if n, err := strconv.Atoi(s); err == nil {
		return n, n >= 1 && n <= 12
	}
	for i, m := range monthNames {
		if s == m {
			return i + 1, true
		}
	}
	for i, full := range []string{"january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december"} {
		if len(s) >= 3 && strings.HasPrefix(full, s) {
			return i + 1, true
		}
	}
	return 0, false
}

// ParseClock reads "HH:MM" (24-hour; "3:05" is fine).
func ParseClock(s string) (hour, minute int, ok bool) {
	h, m, found := strings.Cut(strings.TrimSpace(s), ":")
	if !found || len(m) != 2 {
		return 0, 0, false
	}
	hour, err1 := strconv.Atoi(h)
	minute, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, 0, false
	}
	return hour, minute, true
}

// Validate says what is wrong with c, or returns nil.
func (c Calendar) Validate() error {
	if c.Hour < 0 || c.Hour > 23 || c.Minute < 0 || c.Minute > 59 {
		return fmt.Errorf("the time must be between 00:00 and 23:59")
	}
	if c.Weekday != "" {
		if _, ok := ParseWeekday(c.Weekday); !ok || c.Month != 0 || c.Day != 0 {
			return fmt.Errorf("a weekday cannot be combined with a month or a day of the month")
		}
		return nil
	}
	if c.Month < 0 || c.Month > 12 || c.Day < 0 || c.Day > 31 {
		return fmt.Errorf("the month is 1-12 and the day of the month 1-31")
	}
	if c.Month > 0 && c.Day == 0 {
		return fmt.Errorf("a month needs a day")
	}
	if c.Month > 0 && c.Day > monthDays[c.Month-1] {
		return fmt.Errorf("%s has no day %d", monthNames[c.Month-1], c.Day)
	}
	return nil
}

// OnCalendar is the systemd calendar expression: "Mon *-*-* 03:00:00", "*-*-15 03:00:00", "*-03-15 03:00:00".
func (c Calendar) OnCalendar() string {
	wd, mo, d := "", "*", "*"
	if c.Weekday != "" {
		wd = strings.ToUpper(c.Weekday[:1]) + c.Weekday[1:] + " "
	}
	if c.Month > 0 {
		mo = fmt.Sprintf("%02d", c.Month)
	}
	if c.Day > 0 {
		d = fmt.Sprintf("%02d", c.Day)
	}
	return fmt.Sprintf("%s*-%s-%s %02d:%02d:00", wd, mo, d, c.Hour, c.Minute)
}

// launchdKeys is the body of launchd's StartCalendarInterval dictionary (Sunday is 0, Monday 1).
func (c Calendar) launchdKeys() string {
	var b strings.Builder
	key := func(k string, v int) { b.WriteString("<key>" + k + "</key><integer>" + strconv.Itoa(v) + "</integer>") }
	if c.Weekday != "" {
		for i, w := range weekdayNames {
			if w == c.Weekday {
				key("Weekday", (i+1)%7)
			}
		}
	}
	if c.Month > 0 {
		key("Month", c.Month)
	}
	if c.Day > 0 {
		key("Day", c.Day)
	}
	key("Hour", c.Hour)
	key("Minute", c.Minute)
	return b.String()
}

// schtasksArgs are the schedule arguments of `schtasks /Create` (a yearly task is a monthly one limited to its month).
func (c Calendar) schtasksArgs() []string {
	st := fmt.Sprintf("%02d:%02d", c.Hour, c.Minute)
	switch {
	case c.Weekday != "":
		return []string{"/SC", "WEEKLY", "/D", strings.ToUpper(c.Weekday), "/ST", st}
	case c.Month > 0:
		return []string{"/SC", "MONTHLY", "/M", strings.ToUpper(monthNames[c.Month-1]), "/D", strconv.Itoa(c.Day), "/ST", st}
	case c.Day > 0:
		return []string{"/SC", "MONTHLY", "/D", strconv.Itoa(c.Day), "/ST", st}
	}
	return []string{"/SC", "DAILY", "/ST", st}
}

// cronLine is the crontab line for a machine without a supported scheduler.
func (c Calendar) cronLine(cmd []string) string {
	f := func(n int) string {
		if n == 0 {
			return "*"
		}
		return strconv.Itoa(n)
	}
	wd := "*"
	for i, w := range weekdayNames {
		if w == c.Weekday {
			wd = strconv.Itoa((i + 1) % 7)
		}
	}
	return fmt.Sprintf("%d %d %s %s %s %s", c.Minute, c.Hour, f(c.Day), f(c.Month), wd, strings.Join(cmd, " "))
}

// ScheduleCalendar runs `om <args>` at the times c names. Unlike Schedule it does not also run shortly after boot. A
// run missed because the machine was off is made up for at the next start only where the scheduler does it: systemd
// (Persistent=true) and launchd (on wake) do; a Windows task created here does not, so it waits for the next time.
func (s *Sched) ScheduleCalendar(name string, args []string, c Calendar, description string) (bool, error) {
	if err := c.Validate(); err != nil {
		return false, err
	}
	cmd := s.cmd(args)
	switch {
	case s.linux() && s.hasSystemctl():
		d := s.systemdUserDir()
		if err := write(filepath.Join(d, "om-"+name+".service"), s.systemdService(description, cmd)); err != nil {
			return false, err
		}
		timer := "[Unit]\nDescription=" + description + " (timer)\n\n[Timer]\nOnCalendar=" + c.OnCalendar() +
			"\nPersistent=true\n\n[Install]\nWantedBy=timers.target\n"
		if err := write(filepath.Join(d, "om-"+name+".timer"), timer); err != nil {
			return false, err
		}
		ok := s.Run([]string{"systemctl", "--user", "daemon-reload"}).Code == 0 &&
			s.Run([]string{"systemctl", "--user", "enable", "--now", "om-" + name + ".timer"}).Code == 0
		return ok && s.Run([]string{"systemctl", "--user", "restart", "om-" + name + ".timer"}).Code == 0, nil
	case s.macos():
		plist := s.launchdPlist(name)
		if err := write(plist, s.launchdText(name, cmd, "  <key>StartCalendarInterval</key><dict>"+c.launchdKeys()+"</dict>\n")); err != nil {
			return false, err
		}
		s.Run([]string{"launchctl", "unload", plist})
		return s.Run([]string{"launchctl", "load", plist}).Code == 0, nil
	case s.windows():
		argv := append([]string{"schtasks", "/Create", "/F"}, c.schtasksArgs()...)
		return s.Run(append(argv, "/TN", "om-"+name, "/TR", quoteAll(cmd))).Code == 0, nil
	}
	fmt.Fprintf(s.Out, "No supported scheduler found. Add to `crontab -e`:\n  %s\n", c.cronLine(cmd))
	return false, nil
}
