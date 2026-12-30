// Package activity records what users did (story 019): one row in the
// activity table per action, whatever its result.
package activity

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/minhducnguyen189/dctri/internal/ids"
)

// Actions. The activity table's CHECK lists the same values.
const (
	ContainerStart   = "container.start"
	ContainerStop    = "container.stop"
	ContainerRestart = "container.restart"
	ContainerRemove  = "container.remove"
	ImagePull        = "image.pull"        // story 020: TargetID is the pulled image id, TargetName the ref
	ContainerUpgrade = "container.upgrade" // story 021: TargetID is the old container id
	ImageRemove      = "image.remove"      // TargetID is the image id
	ImagePrune       = "image.prune"       // TargetID is ""; Message says how many images went
	DctriUpdate      = "dctri.update"      // TargetID is the old container id
)

// Results.
const (
	ResultOK    = "ok"
	ResultError = "error"
)

// timeLayout is the fixed-width UTC layout every dctri table uses.
const timeLayout = "2006-01-02T15:04:05.000Z"

// Entry is one action. UserID "" stores NULL.
type Entry struct {
	UserID     string
	Username   string
	Action     string
	TargetID   string
	TargetName string
	Result     string
	Message    string
}

// Store writes the activity table.
type Store struct {
	DB  *sql.DB
	Now func() time.Time // nil means time.Now
}

// Record inserts e with a new UUIDv7 id and the current UTC time.
func (s *Store) Record(ctx context.Context, e Entry) error {
	id, err := ids.New()
	if err != nil {
		return err
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	var userID any
	if e.UserID != "" {
		userID = e.UserID
	}
	if _, err := s.DB.ExecContext(ctx, `
		INSERT INTO activity (id, user_id, username, action, target_id, target_name, result, message, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, userID, e.Username, e.Action, e.TargetID, e.TargetName, e.Result, e.Message,
		now().UTC().Format(timeLayout)); err != nil {
		return fmt.Errorf("record activity %s: %w", e.Action, err)
	}
	return nil
}
