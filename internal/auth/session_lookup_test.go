package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

func newSession(t *testing.T, s *SessionStore) string {
	t.Helper()
	u, err := (&UserStore{DB: s.DB}).CreateFirstAdmin(context.Background(), "admin", "h")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := s.Create(context.Background(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestByUsernameCaseInsensitive(t *testing.T) {
	conn := openDB(t)
	users := &UserStore{DB: conn}
	if _, err := users.CreateFirstAdmin(context.Background(), "Admin", "the-hash"); err != nil {
		t.Fatal(err)
	}
	u, hash, err := users.ByUsername(context.Background(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	if u.Username != "Admin" || !u.IsAdmin || hash != "the-hash" || u.CreatedAt.IsZero() {
		t.Fatalf("got %+v, %q", u, hash)
	}
}

func TestByUsernameUnknownReturnsErrNoUser(t *testing.T) {
	_, _, err := (&UserStore{DB: openDB(t)}).ByUsername(context.Background(), "nobody")
	if !errors.Is(err, ErrNoUser) {
		t.Fatalf("err = %v, want ErrNoUser", err)
	}
}

func TestLookupValid(t *testing.T) {
	c := newClock()
	s := &SessionStore{DB: openDB(t), Now: c.Now}
	token := newSession(t, s)
	sess, u, refreshed, err := s.Lookup(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed || u.Username != "admin" || sess.UserID != u.ID || !sess.ExpiresAt.Equal(c.Now().Add(SessionTTL)) {
		t.Fatalf("got %+v %+v refreshed=%v", sess, u, refreshed)
	}
}

func TestLookupUnknownToken(t *testing.T) {
	s := &SessionStore{DB: openDB(t)}
	newSession(t, s)
	if _, _, _, err := s.Lookup(context.Background(), "bogus"); !errors.Is(err, ErrNoSession) {
		t.Fatalf("err = %v, want ErrNoSession", err)
	}
}

func TestLookupExpired(t *testing.T) {
	c := newClock()
	s := &SessionStore{DB: openDB(t), Now: c.Now}
	token := newSession(t, s)
	c.Advance(SessionTTL)
	if _, _, _, err := s.Lookup(context.Background(), token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("err = %v, want ErrNoSession", err)
	}
}

func TestLookupSlidesAfterAnHour(t *testing.T) {
	c := newClock()
	s := &SessionStore{DB: openDB(t), Now: c.Now}
	token := newSession(t, s)

	c.Advance(59 * time.Minute)
	if _, _, refreshed, err := s.Lookup(context.Background(), token); err != nil || refreshed {
		t.Fatalf("at +59m refreshed=%v err=%v", refreshed, err)
	}
	c.Advance(2 * time.Minute)
	sess, _, refreshed, err := s.Lookup(context.Background(), token)
	if err != nil || !refreshed {
		t.Fatalf("at +61m refreshed=%v err=%v", refreshed, err)
	}
	if want := c.Now().Add(SessionTTL); !sess.ExpiresAt.Equal(want) {
		t.Fatalf("expires %v, want %v", sess.ExpiresAt, want)
	}
	// Still alive past the original expiry thanks to the renewal.
	c.Advance(SessionTTL - time.Minute)
	if _, _, _, err := s.Lookup(context.Background(), token); err != nil {
		t.Fatalf("renewed session expired early: %v", err)
	}
}

func TestDeleteRemovesRow(t *testing.T) {
	s := &SessionStore{DB: openDB(t)}
	token := newSession(t, s)
	if err := s.Delete(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Lookup(context.Background(), token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("err = %v, want ErrNoSession", err)
	}
	if err := s.Delete(context.Background(), token); err != nil {
		t.Fatalf("second delete: %v", err)
	}
}

func TestDeleteExpired(t *testing.T) {
	c := newClock()
	s := &SessionStore{DB: openDB(t), Now: c.Now}
	newSession(t, s)
	if n, err := s.DeleteExpired(context.Background()); err != nil || n != 0 {
		t.Fatalf("live session: n=%d err=%v", n, err)
	}
	c.Advance(SessionTTL)
	if n, err := s.DeleteExpired(context.Background()); err != nil || n != 1 {
		t.Fatalf("expired session: n=%d err=%v", n, err)
	}
}
