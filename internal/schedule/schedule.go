// Package schedule stores scan schedules, checks them, works out when each
// runs next (story 022), and queues their scans when they are due (story 023).
package schedule

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/robfig/cron/v3"

	"github.com/minhducnguyen189/dctri/internal/scan"
)

// Frequency is how a schedule says when it runs.
type Frequency string

const (
	Daily  Frequency = "daily"
	Weekly Frequency = "weekly"
	Cron   Frequency = "cron"
)

// Scope is which images a schedule scans.
type Scope string

const (
	ScopeAll      Scope = "all"      // every tagged image at run time
	ScopeSelected Scope = "selected" // every tag of the chosen repositories
)

const (
	maxNameLen      = 64
	maxRepositories = 500
)

// ErrNotFound means no schedule has the requested id.
var ErrNotFound = errors.New("no such schedule")

// ErrNameTaken means another schedule has this name, ignoring case.
var ErrNameTaken = errors.New("schedule name taken")

// Input is what the admin submits to create or update a schedule.
type Input struct {
	Name         string    `json:"name"`
	Frequency    Frequency `json:"frequency"`
	Time         string    `json:"time"`    // "02:00"; daily and weekly
	Weekday      *int      `json:"weekday"` // 0 = Sunday … 6; weekly
	Cron         string    `json:"cron"`    // 5 fields; cron
	Scope        Scope     `json:"scope"`
	Repositories []string  `json:"repositories"` // selected
	Enabled      bool      `json:"enabled"`
}

// LastRun is the outcome of a schedule's latest run. The counts are
// calculated from the run's scans, so they change until Pending is 0.
type LastRun struct {
	At                         time.Time // when the run was due
	Error                      RunError  // "" unless scans could not be queued
	Succeeded, Failed, Pending int       // the run's scans; Pending is queued or running
}

// RunError is why a run could not queue its scans.
type RunError string

const (
	RunErrRuntime    RunError = "runtime_unavailable" // engine.ErrUnavailable
	RunErrListImages RunError = "list_images"         // any other ListImages error
	RunErrInternal   RunError = "internal"            // Enqueue failed
)

// Schedule is a stored schedule.
type Schedule struct {
	ID string // UUIDv7
	Input
	LastRun *LastRun   // nil until it has run
	NextRun *time.Time // in the server's timezone; nil when disabled
}

// FieldErrors maps an Input JSON field to the message to show under it.
type FieldErrors map[string]string

// Messages shown under the form fields.
const (
	MsgNameTaken = "A schedule with this name already exists"

	msgNameRequired = "Enter a name"
	msgNameTooLong  = "Use 64 characters or fewer"
	msgFrequency    = "Choose a frequency"
	msgTime         = "Enter a time as HH:MM"
	msgWeekday      = "Choose a day"
	msgCronRequired = "Enter a cron expression"
	msgCronInvalid  = "Invalid cron expression: "
	msgScope        = "Choose a scope"
	msgRepositories = "Select at least one repository"
	msgTooManyRepos = "Select 500 repositories or fewer"
)

var timePattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// Validate normalizes in and clears the fields its frequency and scope don't
// use. The errors are empty when the result can be stored.
func Validate(in Input) (Input, FieldErrors) {
	errs := FieldErrors{}
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case in.Name == "":
		errs["name"] = msgNameRequired
	case utf8.RuneCountInString(in.Name) > maxNameLen:
		errs["name"] = msgNameTooLong
	}

	switch in.Frequency {
	case Daily, Weekly:
		in.Cron = ""
		if !timePattern.MatchString(in.Time) {
			errs["time"] = msgTime
		}
		if in.Frequency == Daily {
			in.Weekday = nil
		} else if in.Weekday == nil || *in.Weekday < 0 || *in.Weekday > 6 {
			errs["weekday"] = msgWeekday
		}
	case Cron:
		in.Time, in.Weekday = "", nil
		if strings.TrimSpace(in.Cron) == "" {
			errs["cron"] = msgCronRequired
		} else if _, expr, err := parseCron(in.Cron); err != nil {
			errs["cron"] = msgCronInvalid + err.Error()
		} else {
			in.Cron = expr
		}
	default:
		errs["frequency"] = msgFrequency
	}

	switch in.Scope {
	case ScopeAll:
		in.Repositories = nil
	case ScopeSelected:
		repos := slices.Clone(in.Repositories)
		slices.Sort(repos)
		in.Repositories = slices.Compact(repos)
		if len(in.Repositories) == 0 {
			errs["repositories"] = msgRepositories
		} else if len(in.Repositories) > maxRepositories {
			errs["repositories"] = msgTooManyRepos
		}
		for _, r := range in.Repositories {
			if !scan.ValidRepository(r) {
				errs["repositories"] = fmt.Sprintf("“%s” isn’t a repository name", r)
				break
			}
		}
	default:
		errs["scope"] = msgScope
	}
	return in, errs
}

// Next is the first run of a valid in strictly after now, in now's location.
// ok is false when there is none.
//
// A time the spring clock change skips doesn't run that day. A time the
// autumn change repeats runs once for daily and weekly, at its first
// occurrence; a cron expression can match both.
func Next(in Input, now time.Time) (next time.Time, ok bool) {
	s, err := spec(in)
	if err != nil {
		return time.Time{}, false
	}
	next = s.Next(now)
	for in.Frequency != Cron && !next.IsZero() && repeated(next) {
		next = s.Next(next)
	}
	return next, !next.IsZero()
}

// spec turns any frequency into a cron schedule.
func spec(in Input) (cron.Schedule, error) {
	expr := in.Cron
	if in.Frequency != Cron {
		t, err := time.Parse("15:04", in.Time)
		if err != nil {
			return nil, err
		}
		day := "*"
		if in.Frequency == Weekly && in.Weekday != nil {
			day = fmt.Sprint(*in.Weekday)
		}
		expr = fmt.Sprintf("%d %d * * %s", t.Minute(), t.Hour(), day)
	}
	s, _, err := parseCron(expr)
	return s, err
}

// repeated reports whether t's wall-clock time already happened before the
// clocks went back.
func repeated(t time.Time) bool {
	start, _ := t.ZoneBounds()
	if start.IsZero() {
		return false
	}
	_, before := start.Add(-time.Second).Zone()
	_, after := t.Zone()
	return t.Sub(start) < time.Duration(before-after)*time.Second
}
