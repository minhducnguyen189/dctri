// Package evaluate answers "what would upgrading this image to that tag
// fix?" (story 017). An evaluation makes sure the current image has a recent
// successful scan, pulls the candidate tag through the container engine,
// scans it, and diffs the two scans with scan.Diff (story 015).
//
// Evaluations are stored in candidate_evaluations, which is also the queue:
// Service.Run works through them one at a time, oldest first.
package evaluate

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

// Status is where an evaluation is in its lifecycle.
type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
)

// Step is the part of a running (or failed) evaluation.
type Step string

const (
	StepNone          Step = ""
	StepCurrentScan   Step = "current_scan"
	StepPull          Step = "pull"
	StepCandidateScan Step = "candidate_scan"
)

// Error codes besides engine.PullCode values (which a failed pull stores).
const (
	CodeScanFailed  = "scan_failed" // a scan the evaluation waited for failed or was deleted
	CodeInterrupted = "interrupted" // dctri restarted while it was running
	CodeUserDeleted = "user_deleted"
	CodeTimedOut    = "timed_out"
)

// Evaluation is one candidate tag evaluated against a current image.
type Evaluation struct {
	ID                string // UUIDv7
	ImageID           string // the current image, "sha256:…"
	Repository        string // "nginx", "ghcr.io/owner/name" (engine.ImageTag.Repository)
	CurrentTag        string // "1.25.3"
	CandidateTag      string // "1.27.3"
	Status            Status
	Step              Step // StepNone while queued and once succeeded
	CurrentScanID     *string
	CurrentScanReused bool // an existing scan under scan.DBMaxAge old was used
	CandidateScanID   *string
	CandidateImageID  *string
	PulledSize        int64 // bytes on disk of the candidate image
	Downloaded        bool  // false when the pull downloaded nothing
	ErrorCode         string
	Error             string // the engine's or scan's own message; "" unless failed
	TriggeredByUserID *string
	QueuedAt          time.Time
	StartedAt         *time.Time
	FinishedAt        *time.Time
}

// CurrentRef is the current image's reference, "nginx:1.25.3".
func (e Evaluation) CurrentRef() string { return e.Repository + ":" + e.CurrentTag }

// CandidateRef is the reference pulled and scanned, "nginx:1.27.3".
func (e Evaluation) CandidateRef() string { return e.Repository + ":" + e.CandidateTag }

// Active reports whether the evaluation is queued or running.
func (e Evaluation) Active() bool { return e.Status == StatusQueued || e.Status == StatusRunning }

// FailedScanID is the scan whose failure failed the evaluation, if any.
func (e Evaluation) FailedScanID() *string {
	if e.Status != StatusFailed || e.ErrorCode != CodeScanFailed {
		return nil
	}
	if e.Step == StepCandidateScan {
		return e.CandidateScanID
	}
	return e.CurrentScanID
}

// Request asks for an evaluation of Tag in the repository of Ref, one of the
// current image's tags.
type Request struct {
	ImageID string // "sha256:<64 hex>"
	Ref     string // "nginx:1.25.3"
	Tag     string // "1.27.3"
	UserID  string
}

// ErrBadRequest is wrapped by every Start validation error; Field names the
// offending field for the API.
var ErrBadRequest = errors.New("invalid evaluation request")

// BadRequestError is a Start validation error.
type BadRequestError struct{ Field, Reason string }

func (e *BadRequestError) Error() string {
	return "invalid evaluation request: " + e.Field + ": " + e.Reason
}
func (e *BadRequestError) Unwrap() error { return ErrBadRequest }

// ErrNotFound means no evaluation has the requested id.
var ErrNotFound = errors.New("evaluation not found")

// tagPattern is the OCI distribution tag grammar (story 016's ManualTagForm).
var tagPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

// splitRef splits "repo:tag" at the last ':' after the last '/', so a
// registry port stays in the repository (engine.parseRepoTag's rule).
func splitRef(ref string) (repo, tag string, ok bool) {
	i := strings.LastIndex(ref, ":")
	if i <= 0 || i <= strings.LastIndex(ref, "/") || i == len(ref)-1 || strings.Contains(ref, "@") {
		return "", "", false
	}
	return ref[:i], ref[i+1:], true
}

func validImageID(id string) bool {
	hex, ok := strings.CutPrefix(id, "sha256:")
	return ok && len(hex) == 64 && strings.Trim(hex, "0123456789abcdef") == ""
}

// View is an evaluation as the API shows it.
type View struct {
	Evaluation
	Username  *string              // who started it; nil once deleted
	Progress  *engine.PullProgress // only while pulling
	BlockedBy string               // while queued: the candidate tag of the evaluation it waits for
	// CurrentScanFinishedAt is when the reused current scan finished, for
	// "reused scan from 3 h ago"; nil unless CurrentScanReused.
	CurrentScanFinishedAt *time.Time
	Result                *Result // only when succeeded and both scans still exist
}

// Result is a succeeded evaluation's comparison: current → candidate.
type Result struct {
	CurrentScan, CandidateScan scan.JobView
	Comparison                 scan.Comparison
}
