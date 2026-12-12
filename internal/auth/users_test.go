package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/ids"
)

// unknownID is a well-formed UUIDv7 that no row has.
const unknownID = "01900000-0000-7000-8000-000000000000"

func TestMigrate_0004_ExistingAdminNotFlagged(t *testing.T) {
	conn := openDB(t)
	s := &UserStore{DB: conn}
	if _, err := s.CreateFirstAdmin(context.Background(), "admin", "h"); err != nil {
		t.Fatal(err)
	}
	u, _, err := s.ByUsername(context.Background(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	if u.MustChangePassword {
		t.Fatal("first admin must not be flagged")
	}
}

func TestUserStore_Create_NonAdminFlagged(t *testing.T) {
	conn := openDB(t)
	fixed := time.Date(2026, 12, 7, 9, 30, 0, 0, time.UTC)
	s := &UserStore{DB: conn, Now: func() time.Time { return fixed }}
	if _, err := s.CreateFirstAdmin(context.Background(), "admin", "h"); err != nil {
		t.Fatal(err)
	}
	u, err := s.Create(context.Background(), "bob", "hash-bob")
	if err != nil {
		t.Fatal(err)
	}
	if !ids.Valid(u.ID) || u.Username != "bob" || u.IsAdmin || !u.MustChangePassword || !u.CreatedAt.Equal(fixed) {
		t.Fatalf("Create = %+v", u)
	}
	got, hash, err := s.ByUsername(context.Background(), "BOB")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != u.ID || got.IsAdmin || !got.MustChangePassword || hash != "hash-bob" {
		t.Fatalf("ByUsername = %+v, %q", got, hash)
	}
}

func TestUserStore_Create_TakenCaseInsensitive(t *testing.T) {
	conn := openDB(t)
	s := &UserStore{DB: conn}
	if _, err := s.Create(context.Background(), "alice", "h"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(context.Background(), "Alice", "h"); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("Create duplicate err = %v, want ErrUsernameTaken", err)
	}
	if n := countUsers(t, conn); n != 1 {
		t.Fatalf("users = %d, want 1", n)
	}
}

func TestUserStore_List_OrderedByCreated(t *testing.T) {
	conn := openDB(t)
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	s := &UserStore{DB: conn, Now: func() time.Time { return now }}
	if _, err := s.CreateFirstAdmin(context.Background(), "admin", "h"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(48 * time.Hour)
	if _, err := s.Create(context.Background(), "zoe", "h"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(-24 * time.Hour)
	if _, err := s.Create(context.Background(), "alice", "h"); err != nil {
		t.Fatal(err)
	}
	users, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, u := range users {
		names = append(names, u.Username)
	}
	if len(names) != 3 || names[0] != "admin" || names[1] != "alice" || names[2] != "zoe" {
		t.Fatalf("List order = %v", names)
	}
	if !users[0].IsAdmin || users[0].MustChangePassword || !users[1].MustChangePassword {
		t.Fatalf("List flags = %+v", users)
	}
}

func TestUserStore_ChangePassword_ClearsFlag(t *testing.T) {
	conn := openDB(t)
	s := &UserStore{DB: conn}
	u, err := s.Create(context.Background(), "bob", "old")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangePassword(context.Background(), u.ID, "new", nil); err != nil {
		t.Fatal(err)
	}
	got, hash, err := s.ByUsername(context.Background(), "bob")
	if err != nil {
		t.Fatal(err)
	}
	if got.MustChangePassword || hash != "new" {
		t.Fatalf("after change: %+v, %q", got, hash)
	}
	if h, err := s.PasswordHash(context.Background(), u.ID); err != nil || h != "new" {
		t.Fatalf("PasswordHash = %q, %v", h, err)
	}
}

func TestUserStore_ChangePassword_UnknownUser(t *testing.T) {
	s := &UserStore{DB: openDB(t)}
	if _, err := s.ChangePassword(context.Background(), unknownID, "x", nil); !errors.Is(err, ErrNoUser) {
		t.Fatalf("err = %v, want ErrNoUser", err)
	}
	if _, err := s.PasswordHash(context.Background(), unknownID); !errors.Is(err, ErrNoUser) {
		t.Fatalf("PasswordHash err = %v, want ErrNoUser", err)
	}
}

func TestUserStore_ChangePassword_EndsOtherSessionsKeepsCurrent(t *testing.T) {
	ctx := context.Background()
	conn := openDB(t)
	users := &UserStore{DB: conn}
	sessions := &SessionStore{DB: conn}
	alice, err := users.Create(ctx, "alice", "old")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := users.Create(ctx, "bob", "h")
	if err != nil {
		t.Fatal(err)
	}
	var aliceTokens []string
	for range 3 {
		tok, _, err := sessions.Create(ctx, alice.ID)
		if err != nil {
			t.Fatal(err)
		}
		aliceTokens = append(aliceTokens, tok)
	}
	bobToken, _, err := sessions.Create(ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}

	ended, err := users.ChangePassword(ctx, alice.ID, "new", HashToken(aliceTokens[0]))
	if err != nil {
		t.Fatal(err)
	}
	if ended != 2 {
		t.Fatalf("ended = %d, want 2", ended)
	}
	if _, _, _, err := sessions.Lookup(ctx, aliceTokens[0]); err != nil {
		t.Fatalf("current session: %v, want kept", err)
	}
	for _, tok := range aliceTokens[1:] {
		if _, _, _, err := sessions.Lookup(ctx, tok); !errors.Is(err, ErrNoSession) {
			t.Fatalf("other session: err = %v, want ErrNoSession", err)
		}
	}
	if _, _, _, err := sessions.Lookup(ctx, bobToken); err != nil {
		t.Fatalf("another user's session: %v, want untouched", err)
	}
}

func TestUserStore_ChangePassword_UnknownUserKeepsSessions(t *testing.T) {
	ctx := context.Background()
	conn := openDB(t)
	users := &UserStore{DB: conn}
	sessions := &SessionStore{DB: conn}
	u, err := users.Create(ctx, "bob", "h")
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := sessions.Create(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.ChangePassword(ctx, unknownID, "x", nil); !errors.Is(err, ErrNoUser) {
		t.Fatalf("err = %v, want ErrNoUser", err)
	}
	if _, _, _, err := sessions.Lookup(ctx, tok); err != nil {
		t.Fatalf("unrelated session: %v, want kept", err)
	}
}

func TestSessionStore_Lookup_ReturnsMustChangePassword(t *testing.T) {
	conn := openDB(t)
	users := &UserStore{DB: conn}
	sessions := &SessionStore{DB: conn}
	u, err := users.Create(context.Background(), "bob", "h")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := sessions.Create(context.Background(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, got, _, err := sessions.Lookup(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	if !got.MustChangePassword {
		t.Fatal("Lookup lost MustChangePassword")
	}
	if _, err := users.ChangePassword(context.Background(), u.ID, "h2", HashToken(token)); err != nil {
		t.Fatal(err)
	}
	if _, got, _, _ = sessions.Lookup(context.Background(), token); got.MustChangePassword {
		t.Fatal("flag still set after ChangePassword")
	}
}

func TestUserStore_Delete_RemovesUserAndSessions(t *testing.T) {
	ctx := context.Background()
	conn := openDB(t)
	users := &UserStore{DB: conn}
	sessions := &SessionStore{DB: conn}
	if _, err := users.CreateFirstAdmin(ctx, "admin", "h"); err != nil {
		t.Fatal(err)
	}
	bob, err := users.Create(ctx, "bob", "h")
	if err != nil {
		t.Fatal(err)
	}
	var tokens []string
	for range 2 {
		tok, _, err := sessions.Create(ctx, bob.ID)
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, tok)
	}
	name, err := users.Delete(ctx, bob.ID)
	if err != nil || name != "bob" {
		t.Fatalf("Delete = %q, %v", name, err)
	}
	if _, _, err := users.ByUsername(ctx, "bob"); !errors.Is(err, ErrNoUser) {
		t.Fatalf("ByUsername after delete err = %v, want ErrNoUser", err)
	}
	for _, tok := range tokens {
		if _, _, _, err := sessions.Lookup(ctx, tok); !errors.Is(err, ErrNoSession) {
			t.Fatalf("Lookup after delete err = %v, want ErrNoSession", err)
		}
	}
}

func TestUserStore_Delete_AdminNeverDeleted(t *testing.T) {
	ctx := context.Background()
	conn := openDB(t)
	s := &UserStore{DB: conn}
	admin, err := s.CreateFirstAdmin(ctx, "admin", "h")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete(ctx, admin.ID); !errors.Is(err, ErrNoUser) {
		t.Fatalf("Delete admin err = %v, want ErrNoUser", err)
	}
	if n := countUsers(t, conn); n != 1 {
		t.Fatalf("users = %d, want 1", n)
	}
}

func TestUserStore_Delete_UnknownID(t *testing.T) {
	s := &UserStore{DB: openDB(t)}
	if _, err := s.Delete(context.Background(), unknownID); !errors.Is(err, ErrNoUser) {
		t.Fatalf("Delete unknown err = %v, want ErrNoUser", err)
	}
}

func TestUserStore_Delete_UsernameReusableWithNewID(t *testing.T) {
	ctx := context.Background()
	s := &UserStore{DB: openDB(t)}
	old, err := s.Create(ctx, "bob", "h")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := (&SessionStore{DB: s.DB}).Create(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	again, err := s.Create(ctx, "Bob", "h")
	if err != nil {
		t.Fatalf("recreate after delete: %v", err)
	}
	if again.ID == old.ID {
		t.Fatalf("recreated user reused id %s", old.ID)
	}
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM sessions WHERE user_id = ?`, again.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("recreated user inherited %d sessions", n)
	}
}

// TestUserStore_Delete_SetNullRule proves the deleted-user rule that history
// tables (stories 010, 011, 021, 023) rely on works with this schema and the
// foreign_keys pragma: the row stays, its user reference becomes NULL.
func TestUserStore_Delete_SetNullRule(t *testing.T) {
	ctx := context.Background()
	conn := openDB(t)
	if _, err := conn.Exec(`CREATE TABLE history_probe (
		id                   INTEGER PRIMARY KEY,
		triggered_by_user_id TEXT REFERENCES users (id) ON DELETE SET NULL,
		trigger              TEXT NOT NULL CHECK (trigger IN ('user', 'schedule', 'upgrade')))`); err != nil {
		t.Fatal(err)
	}
	s := &UserStore{DB: conn}
	bob, err := s.Create(ctx, "bob", "h")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT INTO history_probe (triggered_by_user_id, trigger) VALUES (?, 'user')`, bob.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete(ctx, bob.ID); err != nil {
		t.Fatal(err)
	}
	var (
		n    int
		user *string
	)
	if err := conn.QueryRow(`SELECT COUNT(*), MAX(triggered_by_user_id) FROM history_probe`).Scan(&n, &user); err != nil {
		t.Fatal(err)
	}
	if n != 1 || user != nil {
		t.Fatalf("history rows = %d, user = %v; want 1 row with NULL user", n, user)
	}
}
