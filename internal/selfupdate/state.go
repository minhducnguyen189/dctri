// Package selfupdate finds newer dctri releases and replaces dctri's own
// container with one. dctri can't outlive its own stop, so it pulls the image
// and then hands over to a helper container (Helper), which reports through a
// state file in the data volume.
package selfupdate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Status is where an update stands.
type Status string

const (
	StatusRunning        Status = "running"
	StatusSucceeded      Status = "succeeded"
	StatusFailed         Status = "failed" // dctri was never stopped
	StatusRolledBack     Status = "rolled_back"
	StatusRollbackFailed Status = "rollback_failed"
)

// Step is what a running update is doing, or the last thing it did. It is
// saved before it is carried out.
type Step string

const (
	StepPulling   Step = "pulling"
	StepHandover  Step = "handover" // the helper starts and plans; dctri still runs
	StepStopping  Step = "stopping"
	StepCopying   Step = "copying"
	StepCreating  Step = "creating"
	StepStarting  Step = "starting"
	StepWaiting   Step = "waiting"
	StepFinishing Step = "finishing"
)

// State is the state file. Two versions of dctri read it, so fields may be
// added to format 1 but not changed.
type State struct {
	Format         int    `json:"format"`
	ID             string `json:"id"` // UUIDv7
	From           string `json:"from"`
	To             string `json:"to"`
	Status         Status `json:"status"`
	Step           Step   `json:"step"`
	ImageRef       string `json:"imageRef"` // what the container is created from
	ContainerName  string `json:"containerName"`
	OldContainerID string `json:"oldContainerId"`
	NewContainerID string `json:"newContainerId"` // "" until created
	OldImageID     string `json:"oldImageId"`
	NewImageID     string `json:"newImageId"` // "" until pulled
	// RestoringDatabase is saved before the copy is moved back, so a missing
	// copy then means that it was.
	RestoringDatabase bool       `json:"restoringDatabase"`
	Error             string     `json:"error"`
	RollbackError     string     `json:"rollbackError"`
	LogTail           string     `json:"logTail"` // the new container's last lines
	UserID            string     `json:"userId"`
	Username          string     `json:"username"`
	StartedAt         time.Time  `json:"startedAt"`
	FinishedAt        *time.Time `json:"finishedAt"`
	Recorded          bool       `json:"recorded"` // in the activity log
}

const format = 1

// ErrNoState means no update was ever started.
var ErrNoState = errors.New("no update")

// Store keeps the state file and the database copy.
type Store struct{ Dir string }

// NewStore returns the store inside dctri's data directory.
func NewStore(dataDir string) Store { return Store{Dir: filepath.Join(dataDir, "self-update")} }

// DatabaseCopy is where the database from before the update is kept.
func (s Store) DatabaseCopy() string { return filepath.Join(s.Dir, "dctri.db") }

func (s Store) file() string { return filepath.Join(s.Dir, "state.json") }

// Load reads the state. It returns ErrNoState when there is none.
func (s Store) Load() (State, error) {
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, ErrNoState
	}
	if err != nil {
		return State{}, fmt.Errorf("read update state: %w", err)
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return State{}, fmt.Errorf("read update state: %w", err)
	}
	if st.Format != format {
		return State{}, fmt.Errorf("read update state: unknown format %d", st.Format)
	}
	return st, nil
}

// Save replaces the state file in one step, so a reader or a crash never
// sees half of it.
func (s Store) Save(st State) error {
	st.Format = format
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("save update state: %w", err)
	}
	f, err := os.CreateTemp(s.Dir, "state-*.tmp") // mode 0600
	if err != nil {
		return fmt.Errorf("save update state: %w", err)
	}
	_, err = f.Write(b)
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), s.file())
	}
	if err != nil {
		return fmt.Errorf("save update state: %w", errors.Join(err, os.Remove(f.Name())))
	}
	return nil
}
