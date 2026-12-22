// Package pull runs image pulls the admin starts from the Upgrade tab
// (story 020). A pull runs in the background, apart from the request that
// started it, so the admin can leave the page. Jobs live in memory only: a
// restart forgets them, and the activity log is the durable record.
package pull

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

// Status is where a pull is.
type Status string

const (
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	// StatusUpToDate: the tag was already on the host with the same image,
	// and nothing was downloaded (AC 4).
	StatusUpToDate Status = "up_to_date"
	StatusFailed   Status = "failed"
)

// CodeRuntimeUnavailable is the error code of a pull the engine couldn't be
// reached for. Every other code is an engine.PullCode.
const CodeRuntimeUnavailable = "runtime_unavailable"

// Job is one pull.
type Job struct {
	ID         string // UUIDv7
	Ref        string // "nginx:1.27.3"
	Repository string // "nginx"
	Tag        string // "1.27.3"
	Status     Status
	Progress   engine.PullProgress // last reported; zero before the first message
	ScanAfter  bool
	ImageID    string // "sha256:…" once succeeded or up to date
	Size       int64  // bytes on disk of the pulled image
	ScanID     string // the scan queued after the pull; "" when none
	ScanError  string // why the scan couldn't be queued; "" otherwise
	ErrorCode  string // engine.PullCode or CodeRuntimeUnavailable; "" unless failed
	Error      string // the engine's own words; "" unless failed
	UserID     string
	Username   string
	StartedAt  time.Time
	FinishedAt *time.Time
}

// Active reports whether the pull is still running.
func (j Job) Active() bool { return j.Status == StatusRunning }

// Request asks for one pull.
type Request struct {
	Ref       string // "repository:tag", no digest
	ScanAfter bool   // queue a scan of the pulled image (trigger pull)
	UserID    string
	Username  string
}

// ErrBadRequest is wrapped by every *BadRequestError.
var ErrBadRequest = errors.New("invalid pull request")

// BadRequestError names the field that failed validation.
type BadRequestError struct{ Field, Reason string }

func (e *BadRequestError) Error() string {
	return "invalid pull request: " + e.Field + ": " + e.Reason
}
func (e *BadRequestError) Unwrap() error { return ErrBadRequest }

// ErrNotFound means no job has that id (never existed, or pruned, or dctri
// restarted since).
var ErrNotFound = errors.New("pull not found")

// tagPattern is the OCI distribution tag grammar (story 016's ManualTagForm).
var tagPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

// repoPattern is a repository as the registry package names one: an
// optional host (with port), then lower-case path components.
var repoPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(:[0-9]+)?(/[a-z0-9][a-z0-9._-]*)*$`)

// SplitRef splits "repo:tag" at the last ':' after the last '/', so a
// registry port stays in the repository. Digests are refused.
func SplitRef(ref string) (repo, tag string, ok bool) {
	i := strings.LastIndex(ref, ":")
	if i <= 0 || i <= strings.LastIndex(ref, "/") || i == len(ref)-1 || strings.Contains(ref, "@") {
		return "", "", false
	}
	repo, tag = ref[:i], ref[i+1:]
	if !ValidRepository(repo) || !tagPattern.MatchString(tag) {
		return "", "", false
	}
	return repo, tag, true
}

// ValidRepository reports whether repo can name a repository.
func ValidRepository(repo string) bool {
	return len(repo) <= 255 && repoPattern.MatchString(repo)
}
