// Package upgrade replaces a running container with one on another image
// (story 021): stop and rename the old one, create and start the new one,
// wait until it is ready, then remove the old one, or roll back.
//
// Every step is written to SQLite before its engine call, so an upgrade
// interrupted by a restart of dctri is rolled back at the next start.
package upgrade

import (
	"errors"
	"time"
)

// Status is where an upgrade stands.
type Status string

const (
	StatusRunning        Status = "running"
	StatusSucceeded      Status = "succeeded"
	StatusRolledBack     Status = "rolled_back"
	StatusRollbackFailed Status = "rollback_failed"
)

// Step is what a running upgrade is doing, or the last thing it did.
type Step string

const (
	StepStopping    Step = "stopping"
	StepCreating    Step = "creating"
	StepStarting    Step = "starting"
	StepWaiting     Step = "waiting"
	StepFinishing   Step = "finishing"
	StepRollingBack Step = "rolling_back"
)

// Upgrade is one row of container_upgrades.
type Upgrade struct {
	ID             string // UUIDv7
	ContainerName  string
	OldContainerID string
	NewContainerID string // "" until created
	OldImageRef    string // as displayed: "nginx:1.25.3"
	OldImageID     string
	NewImageRef    string // as the engine names it: "docker.io/library/nginx:1.27.3"
	NewImageID     string
	Status         Status
	Step           Step
	HasHealth      bool
	ReadyWithin    time.Duration
	OldKept        bool   // succeeded, but the old container couldn't be removed
	Error          string // why it failed, or why the old container was kept
	RollbackError  string
	LogTail        string // the new container's last lines; not filled by List
	HasLog         bool
	ScanID         *string
	ScanError      string
	UserID         *string
	Username       *string // nil once the user is deleted
	StartedAt      time.Time
	FinishedAt     *time.Time

	// NewContainerLeft is worked out when a rollback_failed upgrade is read:
	// the new container still exists.
	NewContainerLeft bool
}

// Request starts an upgrade of a container to Ref, which must name ImageID.
type Request struct {
	ContainerID, Ref, ImageID string
	UserID, Username          string
}

var (
	// ErrNotFound means there is no upgrade with that id.
	ErrNotFound = errors.New("upgrade not found")
	// ErrBusy means the container is part of a running upgrade.
	ErrBusy = errors.New("upgrade in progress")
)
