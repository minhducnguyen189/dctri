package schedule

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// cronFields are the five fields in order, with the values they accept.
var cronFields = []struct {
	name     string
	min, max int
	option   cron.ParseOption
}{
	{"minute", 0, 59, cron.Minute},
	{"hour", 0, 23, cron.Hour},
	{"day", 1, 31, cron.Dom},
	{"month", 1, 12, cron.Month},
	{"weekday", 0, 6, cron.Dow},
}

var (
	cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	// cronChars keeps the library's extensions out: TZ=…, CRON_TZ=…, @every ….
	cronChars   = regexp.MustCompile(`^[0-9A-Za-z*,/?-]+$`)
	cronSteps   = regexp.MustCompile(`/[0-9]+`)
	cronNumbers = regexp.MustCompile(`[0-9]+`)
	// cronEpoch is where the "does it ever run" search starts. It covers a
	// leap year, so 29 February counts.
	cronEpoch = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
)

// parseCron parses a 5-field cron expression. It returns the schedule and the
// expression with single spaces. Validate shows the
// error to the admin.
func parseCron(expr string) (cron.Schedule, string, error) {
	parts := strings.Fields(expr)
	if len(parts) != len(cronFields) {
		return nil, "", errors.New("enter 5 fields (minute hour day month weekday)")
	}
	for i, f := range cronFields {
		if msg := checkField(parts[i], f.name, f.min, f.max, f.option); msg != "" {
			return nil, "", errors.New(msg)
		}
	}
	expr = strings.Join(parts, " ")
	s, err := cronParser.Parse(expr)
	if err != nil {
		return nil, "", err
	}
	if s.Next(cronEpoch).IsZero() {
		return nil, "", errors.New("no date ever matches")
	}
	return s, expr, nil
}

// checkField returns what is wrong with one field, or "".
func checkField(part, name string, lo, hi int, option cron.ParseOption) string {
	invalid := fmt.Sprintf("%s “%s” isn’t valid", name, part)
	if !cronChars.MatchString(part) {
		return invalid
	}
	if _, err := cron.NewParser(option).Parse(part); err == nil {
		return ""
	}
	for _, n := range cronNumbers.FindAllString(cronSteps.ReplaceAllString(part, ""), -1) {
		if v, err := strconv.Atoi(n); err != nil || v < lo || v > hi {
			return fmt.Sprintf("%s must be %d–%d", name, lo, hi)
		}
	}
	return invalid
}
