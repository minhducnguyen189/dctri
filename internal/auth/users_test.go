package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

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
	if u.ID == 0 || u.Username != "bob" || u.IsAdmin || !u.MustChangePassword || !u.CreatedAt.Equal(fixed) {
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
	if err := s.ChangePassword(context.Background(), u.ID, "new"); err != nil {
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
	if err := s.ChangePassword(context.Background(), 999, "x"); !errors.Is(err, ErrNoUser) {
		t.Fatalf("err = %v, want ErrNoUser", err)
	}
	if _, err := s.PasswordHash(context.Background(), 999); !errors.Is(err, ErrNoUser) {
		t.Fatalf("PasswordHash err = %v, want ErrNoUser", err)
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
	if err := users.ChangePassword(context.Background(), u.ID, "h2"); err != nil {
		t.Fatal(err)
	}
	if _, got, _, _ = sessions.Lookup(context.Background(), token); got.MustChangePassword {
		t.Fatal("flag still set after ChangePassword")
	}
}
