package schedule

import (
	"slices"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

func day(d int) *int { return &d }

func daily(at string) Input {
	return Input{Name: "nightly", Frequency: Daily, Time: at, Scope: ScopeAll, Enabled: true}
}

func cronInput(expr string) Input {
	return Input{Name: "custom", Frequency: Cron, Cron: expr, Scope: ScopeAll, Enabled: true}
}

func berlin(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestParseCron_Rejects(t *testing.T) {
	for expr, want := range map[string]string{
		"0 25 * * *":                   "hour must be 0–23",
		"60 * * * *":                   "minute must be 0–59",
		"0 0 0 * *":                    "day must be 1–31",
		"0 0 * 13 *":                   "month must be 1–12",
		"0 0 * * 7":                    "weekday must be 0–6",
		"0 99999999999999999999 * * *": "hour must be 0–23",
		"0 */0 * * *":                  "hour “*/0” isn’t valid",
		"0 5-2 * * *":                  "hour “5-2” isn’t valid",
		"0 0 */0 * *":                  "day “*/0” isn’t valid",
		"0 abc * * *":                  "hour “abc” isn’t valid",
		"0 1,, * * *":                  "",
		"0 2 * *":                      "enter 5 fields (minute hour day month weekday)",
		"0 0 2 * * *":                  "enter 5 fields (minute hour day month weekday)",
		"@daily":                       "enter 5 fields (minute hour day month weekday)",
		"@every 1h":                    "enter 5 fields (minute hour day month weekday)",
		"TZ=UTC 0 2 * *":               "minute “TZ=UTC” isn’t valid",
		"TZ=UTC 0 2 * * *":             "enter 5 fields (minute hour day month weekday)",
		"@daily 0 2 * *":               "minute “@daily” isn’t valid",
		"0 0 30 2 *":                   "no date ever matches",
	} {
		_, _, err := parseCron(expr)
		if want == "" { // accepted or refused, but never a panic
			continue
		}
		if err == nil || err.Error() != want {
			t.Errorf("parseCron(%q) = %v, want %q", expr, err, want)
		}
	}
}

func TestParseCron_Accepts(t *testing.T) {
	for expr, want := range map[string]string{
		"*/15 * * * *":         "*/15 * * * *",
		"0 2 * * MON-FRI":      "0 2 * * MON-FRI",
		"0 0 29 2 *":           "0 0 29 2 *",
		"  0   2 1,15 jan ?  ": "0 2 1,15 jan ?",
	} {
		if _, got, err := parseCron(expr); err != nil || got != want {
			t.Errorf("parseCron(%q) = %q, %v; want %q", expr, got, err, want)
		}
	}
}

func TestValidate(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*Input)
		field  string
		msg    string
	}{
		"empty name":       {func(in *Input) { in.Name = "  " }, "name", msgNameRequired},
		"long name":        {func(in *Input) { in.Name = strings.Repeat("ü", 65) }, "name", msgNameTooLong},
		"no frequency":     {func(in *Input) { in.Frequency = "" }, "frequency", msgFrequency},
		"24:00":            {func(in *Input) { in.Time = "24:00" }, "time", msgTime},
		"2:00":             {func(in *Input) { in.Time = "2:00" }, "time", msgTime},
		"no time":          {func(in *Input) { in.Time = "" }, "time", msgTime},
		"weekly, no day":   {func(in *Input) { in.Frequency = Weekly }, "weekday", msgWeekday},
		"weekly, day 7":    {func(in *Input) { in.Frequency, in.Weekday = Weekly, day(7) }, "weekday", msgWeekday},
		"empty cron":       {func(in *Input) { in.Frequency = Cron }, "cron", msgCronRequired},
		"bad cron":         {func(in *Input) { in.Frequency, in.Cron = Cron, "0 25 * * *" }, "cron", "Invalid cron expression: hour must be 0–23"},
		"no scope":         {func(in *Input) { in.Scope = "" }, "scope", msgScope},
		"nothing selected": {func(in *Input) { in.Scope = ScopeSelected }, "repositories", msgRepositories},
		"tagged repository": {func(in *Input) { in.Scope, in.Repositories = ScopeSelected, []string{"nginx:1"} },
			"repositories", "“nginx:1” isn’t a repository name"},
	} {
		in := daily("02:00")
		tc.change(&in)
		_, errs := Validate(in)
		if len(errs) != 1 || errs[tc.field] != tc.msg {
			t.Errorf("%s: errors = %v, want %s: %q", name, errs, tc.field, tc.msg)
		}
	}
}

func TestValidate_NormalizesAndClearsUnusedFields(t *testing.T) {
	full := Input{Name: " x ", Time: "02:00", Weekday: day(0), Cron: "0  2 * * *", Repositories: []string{"redis", "nginx", "redis"}}

	in := full
	in.Frequency, in.Scope = Daily, ScopeAll
	got, errs := Validate(in)
	if len(errs) != 0 || got.Name != "x" || got.Weekday != nil || got.Cron != "" || got.Repositories != nil {
		t.Errorf("daily = %+v, %v", got, errs)
	}
	in.Frequency, in.Scope = Weekly, ScopeSelected
	got, errs = Validate(in)
	if len(errs) != 0 || got.Weekday == nil || got.Cron != "" || !slices.Equal(got.Repositories, []string{"nginx", "redis"}) {
		t.Errorf("weekly = %+v, %v", got, errs)
	}
	in.Frequency = Cron
	got, errs = Validate(in)
	if len(errs) != 0 || got.Time != "" || got.Weekday != nil || got.Cron != "0 2 * * *" {
		t.Errorf("cron = %+v, %v", got, errs)
	}
}

func TestNext(t *testing.T) {
	loc := berlin(t)
	weekly := daily("03:30")
	weekly.Frequency, weekly.Weekday = Weekly, day(0)
	tue := func(h, m int) time.Time { return time.Date(2026, 12, 8, h, m, 0, 0, loc) }
	for name, tc := range map[string]struct {
		in   Input
		now  time.Time
		want string
	}{
		"later today":    {daily("02:00"), tue(1, 59), "2026-12-08T02:00:00+01:00"},
		"exactly now":    {daily("02:00"), tue(2, 0), "2026-12-09T02:00:00+01:00"},
		"passed today":   {daily("02:00"), tue(10, 0), "2026-12-09T02:00:00+01:00"},
		"weekly":         {weekly, tue(10, 0), "2026-12-13T03:30:00+01:00"},
		"cron":           {cronInput("0 9-17/4 * * MON-FRI"), tue(10, 0), "2026-12-08T13:00:00+01:00"},
		"other timezone": {daily("02:00"), tue(2, 30).UTC(), "2026-12-08T02:00:00Z"},
		"next leap day":  {cronInput("0 0 29 2 *"), tue(0, 0), "2028-02-29T00:00:00+01:00"},
		"day or weekday": {cronInput("0 0 13 * WED"), tue(0, 0), "2026-12-09T00:00:00+01:00"},
	} {
		got, ok := Next(tc.in, tc.now)
		if !ok || got.Format(time.RFC3339) != tc.want {
			t.Errorf("%s: Next = %s (%v), want %s", name, got.Format(time.RFC3339), ok, tc.want)
		}
	}
}

func TestNext_ClockChanges(t *testing.T) {
	loc := berlin(t)
	runs := func(in Input, from time.Time, n int) []string {
		var out []string
		for range n {
			next, ok := Next(in, from)
			if !ok {
				t.Fatal("no next run")
			}
			out, from = append(out, next.Format("2006-01-02T15:04Z07:00")), next
		}
		return out
	}
	// 28 March 2027: 02:00 becomes 03:00, so there is no 02:30.
	spring := time.Date(2027, 3, 27, 0, 0, 0, 0, loc)
	if got, want := runs(daily("02:30"), spring, 2), []string{"2027-03-27T02:30+01:00", "2027-03-29T02:30+02:00"}; !slices.Equal(got, want) {
		t.Errorf("spring = %v, want %v", got, want)
	}
	// 25 October 2026: 03:00 becomes 02:00, so 02:30 happens twice.
	autumn := time.Date(2026, 10, 24, 12, 0, 0, 0, loc)
	if got, want := runs(daily("02:30"), autumn, 2), []string{"2026-10-25T02:30+02:00", "2026-10-26T02:30+01:00"}; !slices.Equal(got, want) {
		t.Errorf("autumn = %v, want %v", got, want)
	}
	if got, want := runs(cronInput("30 2 * * *"), autumn, 2), []string{"2026-10-25T02:30+02:00", "2026-10-25T02:30+01:00"}; !slices.Equal(got, want) {
		t.Errorf("autumn cron = %v, want %v", got, want)
	}
}
