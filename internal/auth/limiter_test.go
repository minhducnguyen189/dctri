package auth

import (
	"context"
	"strings"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) Now() time.Time          { return c.t }
func (c *clock) Advance(d time.Duration) { c.t = c.t.Add(d) }

func newClock() *clock { return &clock{t: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)} }

func fail(t *testing.T, l *LoginLimiter, key string, n int) (lockedBy bool) {
	t.Helper()
	for i := 0; i < n; i++ {
		locked, err := l.RecordFailure(context.Background(), key)
		if err != nil {
			t.Fatal(err)
		}
		lockedBy = locked
	}
	return lockedBy
}

func isLocked(t *testing.T, l *LoginLimiter, key string) bool {
	t.Helper()
	_, locked, err := l.Check(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	return locked
}

func TestNineFailuresNotLocked(t *testing.T) {
	c := newClock()
	l := &LoginLimiter{DB: openDB(t), Now: c.Now}
	if fail(t, l, "alice", 9) {
		t.Fatal("9th failure reported a lock")
	}
	if isLocked(t, l, "alice") {
		t.Fatal("locked after 9 failures")
	}
}

func TestTenFailuresLocks(t *testing.T) {
	c := newClock()
	l := &LoginLimiter{DB: openDB(t), Now: c.Now}
	if fail(t, l, "alice", 9) {
		t.Fatal("locked early")
	}
	if !fail(t, l, "alice", 1) {
		t.Fatal("10th failure did not report a lock")
	}
	until, locked, err := l.Check(context.Background(), "alice")
	if err != nil || !locked {
		t.Fatalf("Check = %v, %v", locked, err)
	}
	if want := c.Now().Add(LockDuration); !until.Equal(want) {
		t.Fatalf("locked until %v, want %v", until, want)
	}
}

func TestFailuresOutsideWindowDontCount(t *testing.T) {
	c := newClock()
	l := &LoginLimiter{DB: openDB(t), Now: c.Now}
	fail(t, l, "alice", 9)
	c.Advance(16 * time.Minute)
	if fail(t, l, "alice", 1) || isLocked(t, l, "alice") {
		t.Fatal("old failures counted towards a lock")
	}
}

func TestLockExpiresAfter15Min(t *testing.T) {
	c := newClock()
	l := &LoginLimiter{DB: openDB(t), Now: c.Now}
	fail(t, l, "alice", 10)
	c.Advance(LockDuration - time.Second)
	if !isLocked(t, l, "alice") {
		t.Fatal("lock ended early")
	}
	c.Advance(time.Second)
	if isLocked(t, l, "alice") {
		t.Fatal("still locked after 15 minutes")
	}
	// The counter started over when the lock began.
	if fail(t, l, "alice", 1) {
		t.Fatal("one failure after a lock locked again")
	}
}

func TestResetClearsFailures(t *testing.T) {
	c := newClock()
	l := &LoginLimiter{DB: openDB(t), Now: c.Now}
	fail(t, l, "alice", 9)
	if err := l.Reset(context.Background(), "alice"); err != nil {
		t.Fatal(err)
	}
	if fail(t, l, "alice", 1) {
		t.Fatal("failures survived Reset")
	}
}

func TestKeysAreIndependent(t *testing.T) {
	c := newClock()
	l := &LoginLimiter{DB: openDB(t), Now: c.Now}
	fail(t, l, "alice", 10)
	if isLocked(t, l, "bob") {
		t.Fatal("bob locked by alice's failures")
	}
}

func TestUsernameKeyNormalizes(t *testing.T) {
	if got := UsernameKey("  Alice "); got != "alice" {
		t.Fatalf("UsernameKey = %q", got)
	}
	long := strings.Repeat("é", 100)
	if got := []rune(UsernameKey(long)); len(got) != 64 {
		t.Fatalf("key has %d runes, want 64", len(got))
	}
}

func TestPrune(t *testing.T) {
	c := newClock()
	conn := openDB(t)
	l := &LoginLimiter{DB: conn, Now: c.Now}
	fail(t, l, "alice", 10) // lock, failures deleted
	fail(t, l, "bob", 3)
	c.Advance(16 * time.Minute)
	n, err := l.Prune(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 4 {
		t.Fatalf("pruned %d rows, want 4 (3 failures + 1 lockout)", n)
	}
	var left int
	if err := conn.QueryRow(`SELECT (SELECT COUNT(*) FROM login_failures) + (SELECT COUNT(*) FROM login_lockouts)`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("%d rows left after prune", left)
	}
}
