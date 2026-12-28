package scan

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Status is where a job is in its lifecycle.
type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
)

// Trigger records why a scan ran (the deleted-user rule, design #5).
type Trigger string

const (
	TriggerUser      Trigger = "user"      // someone clicked Scan (story 011)
	TriggerSchedule  Trigger = "schedule"  // a scan schedule (story 023)
	TriggerUpgrade   Trigger = "upgrade"   // a container was recreated on a new image (story 021)
	TriggerCandidate Trigger = "candidate" // a candidate-tag evaluation (story 017)
	TriggerPull      Trigger = "pull"      // "Scan after pull" in the Pull dialog (story 020)
)

// Severity is a vulnerability's severity as Trivy reports it.
type Severity string

const (
	SeverityCritical Severity = "CRITICAL"
	SeverityHigh     Severity = "HIGH"
	SeverityMedium   Severity = "MEDIUM"
	SeverityLow      Severity = "LOW"
	SeverityUnknown  Severity = "UNKNOWN"
)

// normalizeSeverity upper-cases s and maps anything outside the five Trivy
// severities to UNKNOWN; ok is false when it had to.
func normalizeSeverity(s string) (sev Severity, ok bool) {
	switch v := Severity(strings.ToUpper(strings.TrimSpace(s))); v {
	case SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityUnknown:
		return v, true
	default:
		return SeverityUnknown, false
	}
}

// ErrNotFound means no scan job has the requested id.
var ErrNotFound = errors.New("scan job not found")

// ErrNotSucceeded means a scan that must have succeeded is queued, running or
// failed (story 015: only succeeded scans can be compared).
var ErrNotSucceeded = errors.New("scan has not succeeded")

// ErrRunning means a scan can't be deleted because it is running.
var ErrRunning = errors.New("scan is running")

// ErrBadRequest is wrapped by every Enqueue validation error.
var ErrBadRequest = errors.New("invalid scan request")

// Request asks for a scan of one local image.
type Request struct {
	ImageID  string  // "sha256:<64 hex>", as engine.Image.ID
	ImageRef string  // "nginx:1.27"; "" when the image is untagged
	Trigger  Trigger // user, schedule, upgrade, candidate or pull
	UserID   *string // required for user, upgrade, candidate and pull; nil for schedule

	ScheduleID   string // required for schedule, "" for every other trigger
	ScheduleName string // required for schedule, "" for every other trigger
}

func (r Request) validate() error {
	hex, ok := strings.CutPrefix(r.ImageID, "sha256:")
	if !ok || len(hex) != 64 || strings.Trim(hex, "0123456789abcdef") != "" {
		return fmt.Errorf("%w: image id %q is not sha256:<64 hex>", ErrBadRequest, r.ImageID)
	}
	switch r.Trigger {
	case TriggerUser, TriggerUpgrade, TriggerCandidate, TriggerPull:
		if r.UserID == nil || *r.UserID == "" {
			return fmt.Errorf("%w: trigger %q needs a user", ErrBadRequest, r.Trigger)
		}
		if r.ScheduleID != "" || r.ScheduleName != "" {
			return fmt.Errorf("%w: trigger %q must not have a schedule", ErrBadRequest, r.Trigger)
		}
	case TriggerSchedule:
		if r.UserID != nil {
			return fmt.Errorf("%w: trigger %q must not have a user", ErrBadRequest, r.Trigger)
		}
		if r.ScheduleID == "" || r.ScheduleName == "" {
			return fmt.Errorf("%w: trigger %q needs a schedule", ErrBadRequest, r.Trigger)
		}
	default:
		return fmt.Errorf("%w: unknown trigger %q", ErrBadRequest, r.Trigger)
	}
	return nil
}

// Job is one scan, queued, running or finished.
type Job struct {
	ID       string // UUIDv7
	ImageID  string // "sha256:…"
	ImageRef string // "nginx:1.27"; "" when the image was untagged
	Status   Status
	Trigger  Trigger
	// TriggeredByUserID is nil for a scheduled scan, or once the user who
	// triggered it has been deleted.
	TriggeredByUserID *string
	QueuedAt          time.Time
	StartedAt         *time.Time
	FinishedAt        *time.Time // the scan timestamp
	Error             string     // "" unless Status is failed
	TrivyVersion      string     // "0.77.0"
	DBVersion         int        // Trivy DB schema version, e.g. 2
	DBUpdatedAt       *time.Time // when the Trivy DB was built
}

// Vulnerability is one finding of a scan.
type Vulnerability struct {
	ID               string // UUIDv7
	ScanID           string
	Target           string // "nginx:1.27 (debian 12.8)", "usr/local/bin/app"
	VulnerabilityID  string // "CVE-2024-9143"
	PkgName          string
	InstalledVersion string
	FixedVersion     string // "" when no fix is available
	Severity         Severity
	Title            string
	PrimaryURL       string
}

// scanRef is the reference Trivy scans: the repo:tag, or the bare hex id for
// an untagged image (Trivy can't parse "sha256:…" as a reference).
func scanRef(j Job) string {
	if j.ImageRef != "" {
		return j.ImageRef
	}
	return strings.TrimPrefix(j.ImageID, "sha256:")
}

// shortID is the 12-character id `docker images` shows.
func shortID(id string) string {
	hex := strings.TrimPrefix(id, "sha256:")
	if len(hex) > 12 {
		return hex[:12]
	}
	if hex == "" {
		return "unknown"
	}
	return hex
}

// Counts is a succeeded scan's findings per severity. The same vulnerability
// in the same package and version counts once, even when Trivy reports it
// under several targets.
type Counts struct {
	Critical, High, Medium, Low, Unknown int
}

// JobView is a job as the UI lists it (story 011).
type JobView struct {
	Job
	// Username of whoever triggered the job; nil for a schedule, or once
	// that user has been deleted (the UI shows "(deleted user)").
	Username *string
	// ScheduleName is the schedule's name when it queued the job, kept after
	// the schedule is renamed or deleted; nil for every other trigger.
	ScheduleName *string
	// Counts is set only for succeeded jobs.
	Counts *Counts
}

// Finding is one row of a scan result: the scan's vulnerabilities grouped by
// (severity, vulnerability id, package, installed version), the key Counts
// uses, so a severity's count always equals its number of findings.
type Finding struct {
	Severity         Severity
	VulnerabilityID  string
	PkgName          string
	InstalledVersion string
	FixedVersion     string   // first non-empty in the group; "" = no fix
	Title            string   // from the group's first row (by id)
	PrimaryURL       string   // from the group's first row (by id)
	Targets          []string // distinct, in first-seen order
}

// severityRank orders severities CRITICAL first, UNKNOWN last.
func severityRank(s Severity) int {
	switch s {
	case SeverityCritical:
		return 0
	case SeverityHigh:
		return 1
	case SeverityMedium:
		return 2
	case SeverityLow:
		return 3
	default:
		return 4
	}
}
