package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Login lockout policy (story 003, AC 5): MaxFailures failed logins for one
// username within FailureWindow lock that username for LockDuration.
const (
	MaxFailures   = 10
	FailureWindow = 15 * time.Minute
	LockDuration  = 15 * time.Minute
)

const maxUsernameKeyRunes = 64

// UsernameKey is the limiter key for a typed username: trimmed, lower-cased
// and cut to 64 runes, so "Alice " and "alice" share one counter.
func UsernameKey(username string) string {
	k := []rune(strings.ToLower(strings.TrimSpace(username)))
	if len(k) > maxUsernameKeyRunes {
		k = k[:maxUsernameKeyRunes]
	}
	return string(k)
}

// LoginLimiter counts failed logins per username key in SQLite, so a restart
// does not reset a lockout.
type LoginLimiter struct {
	DB  *sql.DB
	Now func() time.Time // defaults to time.Now

	mu   sync.Mutex
	keys map[string]*keyLock // the keys with an attempt in progress
}

type keyLock struct {
	turn chan struct{} // buffered(1): held by the attempt in progress
	uses int           // that attempt and the ones waiting
}

// Acquire waits until no other attempt for key is in progress. Hold it from
// Check until the outcome is recorded: attempts sent at the same time would
// otherwise all pass Check before any of them counts. It fails only when ctx
// ends first.
func (l *LoginLimiter) Acquire(ctx context.Context, key string) (release func(), err error) {
	l.mu.Lock()
	k := l.keys[key]
	if k == nil {
		if l.keys == nil {
			l.keys = map[string]*keyLock{}
		}
		k = &keyLock{turn: make(chan struct{}, 1)}
		l.keys[key] = k
	}
	k.uses++
	l.mu.Unlock()

	leave := func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if k.uses--; k.uses == 0 {
			delete(l.keys, key)
		}
	}
	select {
	case k.turn <- struct{}{}:
		return func() { <-k.turn; leave() }, nil
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
}

func (l *LoginLimiter) now() time.Time {
	if l.Now != nil {
		return l.Now().UTC()
	}
	return time.Now().UTC()
}

// Check reports whether key is locked, and until when.
func (l *LoginLimiter) Check(ctx context.Context, key string) (time.Time, bool, error) {
	var until string
	err := l.DB.QueryRowContext(ctx,
		`SELECT locked_until FROM login_lockouts WHERE username_key = ? AND locked_until > ?`,
		key, l.now().Format(timeLayout)).Scan(&until)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("check lockout: %w", err)
	}
	t, err := time.Parse(timeLayout, until)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("check lockout: %w", err)
	}
	return t, true, nil
}

// RecordFailure counts one failed login for key. When the count within
// FailureWindow reaches MaxFailures, key is locked for LockDuration and its
// counter starts over. It reports whether this failure started a lock.
func (l *LoginLimiter) RecordFailure(ctx context.Context, key string) (bool, error) {
	now := l.now().Truncate(time.Millisecond)
	tx, err := l.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("record failure: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO login_failures (username_key, failed_at) VALUES (?, ?)`,
		key, now.Format(timeLayout)); err != nil {
		return false, fmt.Errorf("record failure: %w", err)
	}
	var n int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM login_failures WHERE username_key = ? AND failed_at > ?`,
		key, now.Add(-FailureWindow).Format(timeLayout)).Scan(&n); err != nil {
		return false, fmt.Errorf("record failure: %w", err)
	}
	locked := n >= MaxFailures
	if locked {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO login_lockouts (username_key, locked_until) VALUES (?, ?)
			ON CONFLICT (username_key) DO UPDATE SET locked_until = excluded.locked_until`,
			key, now.Add(LockDuration).Format(timeLayout)); err != nil {
			return false, fmt.Errorf("record failure: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM login_failures WHERE username_key = ?`, key); err != nil {
			return false, fmt.Errorf("record failure: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("record failure: %w", err)
	}
	return locked, nil
}

// Reset forgets key's failed logins after a successful login.
func (l *LoginLimiter) Reset(ctx context.Context, key string) error {
	if _, err := l.DB.ExecContext(ctx, `DELETE FROM login_failures WHERE username_key = ?`, key); err != nil {
		return fmt.Errorf("reset failures: %w", err)
	}
	return nil
}

// Prune deletes failures older than FailureWindow and expired lockouts.
func (l *LoginLimiter) Prune(ctx context.Context) (int64, error) {
	now := l.now()
	r1, err := l.DB.ExecContext(ctx, `DELETE FROM login_failures WHERE failed_at <= ?`,
		now.Add(-FailureWindow).Format(timeLayout))
	if err != nil {
		return 0, fmt.Errorf("prune failures: %w", err)
	}
	r2, err := l.DB.ExecContext(ctx, `DELETE FROM login_lockouts WHERE locked_until <= ?`, now.Format(timeLayout))
	if err != nil {
		return 0, fmt.Errorf("prune lockouts: %w", err)
	}
	a, _ := r1.RowsAffected()
	b, _ := r2.RowsAffected()
	return a + b, nil
}
