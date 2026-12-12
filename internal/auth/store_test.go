package auth

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/ids"
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Open(ctx, filepath.Join(t.TempDir(), "dctri.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.Migrate(ctx, conn, db.Migrations); err != nil {
		t.Fatal(err)
	}
	return conn
}

func countUsers(t *testing.T, conn *sql.DB) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAny(t *testing.T) {
	conn := openDB(t)
	s := &UserStore{DB: conn}
	if any, err := s.Any(context.Background()); err != nil || any {
		t.Fatalf("Any on empty = %v, %v", any, err)
	}
	if _, err := s.CreateFirstAdmin(context.Background(), "admin", "h"); err != nil {
		t.Fatal(err)
	}
	if any, err := s.Any(context.Background()); err != nil || !any {
		t.Fatalf("Any after create = %v, %v", any, err)
	}
}

func TestCreateFirstAdmin(t *testing.T) {
	conn := openDB(t)
	fixed := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	s := &UserStore{DB: conn, Now: func() time.Time { return fixed }}
	u, err := s.CreateFirstAdmin(context.Background(), "Admin", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if !ids.Valid(u.ID) || u.Username != "Admin" || !u.IsAdmin || !u.CreatedAt.Equal(fixed) {
		t.Fatalf("user = %+v", u)
	}
	var hash, created string
	var admin int
	conn.QueryRow(`SELECT password_hash, is_admin, created_at FROM users WHERE id = ?`, u.ID).Scan(&hash, &admin, &created)
	if hash != "hash" || admin != 1 || created != "2026-12-06T10:00:00.000Z" {
		t.Fatalf("row = %q %d %q", hash, admin, created)
	}
}

func TestCreateFirstAdminTwiceReturnsErrAlreadySetUp(t *testing.T) {
	conn := openDB(t)
	s := &UserStore{DB: conn}
	if _, err := s.CreateFirstAdmin(context.Background(), "admin", "h"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFirstAdmin(context.Background(), "other", "h"); !errors.Is(err, ErrAlreadySetUp) {
		t.Fatalf("second create err = %v, want ErrAlreadySetUp", err)
	}
	if n := countUsers(t, conn); n != 1 {
		t.Fatalf("users = %d", n)
	}
}

func TestCreateFirstAdminConcurrent(t *testing.T) {
	conn := openDB(t)
	s := &UserStore{DB: conn}
	const n = 20
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.CreateFirstAdmin(context.Background(), "admin"+string(rune('a'+i)), "h")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	var ok, already int
	for err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrAlreadySetUp):
			already++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if ok != 1 || already != n-1 || countUsers(t, conn) != 1 {
		t.Fatalf("ok=%d already=%d users=%d", ok, already, countUsers(t, conn))
	}
}

func TestOneAdminIndex(t *testing.T) {
	conn := openDB(t)
	if _, err := conn.Exec(`INSERT INTO users (username, password_hash, is_admin, created_at) VALUES ('a', 'h', 1, 'x')`); err != nil {
		t.Fatal(err)
	}
	_, err := conn.Exec(`INSERT INTO users (username, password_hash, is_admin, created_at) VALUES ('b', 'h', 1, 'x')`)
	if !isUniqueViolation(err) {
		t.Fatalf("second admin insert err = %v, want unique violation", err)
	}
	if _, err := conn.Exec(`INSERT INTO users (username, password_hash, is_admin, created_at) VALUES ('c', 'h', 0, 'x')`); err != nil {
		t.Fatalf("non-admin insert: %v", err)
	}
}

func TestUsernameUniqueIgnoresCase(t *testing.T) {
	conn := openDB(t)
	conn.Exec(`INSERT INTO users (username, password_hash, created_at) VALUES ('Admin', 'h', 'x')`)
	if _, err := conn.Exec(`INSERT INTO users (username, password_hash, created_at) VALUES ('admin', 'h', 'x')`); !isUniqueViolation(err) {
		t.Fatalf("err = %v, want unique violation", err)
	}
}

func TestCreateStoresHashNotToken(t *testing.T) {
	conn := openDB(t)
	u, _ := (&UserStore{DB: conn}).CreateFirstAdmin(context.Background(), "admin", "h")
	token, _, err := (&SessionStore{DB: conn}).Create(context.Background(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := base64.RawURLEncoding.DecodeString(token); err != nil || len(raw) != 32 {
		t.Fatalf("token %q: len=%d err=%v", token, len(raw), err)
	}
	var stored []byte
	if err := conn.QueryRow(`SELECT token_hash FROM sessions WHERE user_id = ?`, u.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if string(stored) != string(HashToken(token)) || string(stored) == token {
		t.Fatal("stored value is not sha256(token)")
	}
}

func TestCreateSetsSevenDayExpiry(t *testing.T) {
	conn := openDB(t)
	u, _ := (&UserStore{DB: conn}).CreateFirstAdmin(context.Background(), "admin", "h")
	fixed := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	_, sess, err := (&SessionStore{DB: conn, Now: func() time.Time { return fixed }}).Create(context.Background(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !sess.ExpiresAt.Equal(fixed.Add(7 * 24 * time.Hour)) {
		t.Fatalf("ExpiresAt = %v", sess.ExpiresAt)
	}
	var exp string
	conn.QueryRow(`SELECT expires_at FROM sessions`).Scan(&exp)
	if exp != "2026-12-13T10:00:00.000Z" {
		t.Fatalf("expires_at = %q", exp)
	}
}

func TestDeleteUserCascadesSessions(t *testing.T) {
	conn := openDB(t)
	u, _ := (&UserStore{DB: conn}).CreateFirstAdmin(context.Background(), "admin", "h")
	if _, _, err := (&SessionStore{DB: conn}).Create(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`DELETE FROM users WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	conn.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&n)
	if n != 0 {
		t.Fatalf("sessions left = %d", n)
	}
}
