package db

import (
	"context"
	"io/fs"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// upTo returns the embedded migrations whose version is at most max.
func upTo(t *testing.T, max int) fs.FS {
	t.Helper()
	list, err := listMigrations(Migrations)
	if err != nil {
		t.Fatal(err)
	}
	out := fstest.MapFS{}
	for _, m := range list {
		if m.version > max {
			continue
		}
		body, err := fs.ReadFile(Migrations, m.name)
		if err != nil {
			t.Fatal(err)
		}
		out[m.name] = &fstest.MapFile{Data: body}
	}
	return out
}

var uuidV7 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestMigrate_0005_ConvertsUserIDsToUUIDv7(t *testing.T) {
	ctx := context.Background()
	conn, _ := openTemp(t)
	if err := Migrate(ctx, conn, upTo(t, 4)); err != nil {
		t.Fatal(err)
	}
	// A database as story 004 left it: an admin and a user, each with a session.
	for _, q := range []string{
		`INSERT INTO users (id, username, password_hash, is_admin, created_at) VALUES (1, 'admin', 'h1', 1, '2026-12-06T09:12:03.120Z')`,
		`INSERT INTO users (id, username, password_hash, is_admin, must_change_password, created_at) VALUES (2, 'bob', 'h2', 0, 1, '2026-12-07T10:00:00.000Z')`,
		`INSERT INTO sessions VALUES (x'01', 1, 't', 't', '2099-01-01T00:00:00.000Z')`,
		`INSERT INTO sessions VALUES (x'02', 2, 't', 't', '2099-01-01T00:00:00.000Z')`,
		`INSERT INTO sessions VALUES (x'03', 2, 't', 't', '2099-01-01T00:00:00.000Z')`,
	} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	if err := Migrate(ctx, conn, Migrations); err != nil {
		t.Fatal(err)
	}

	type row struct {
		id, name, hash, created string
		admin, mustChange       bool
	}
	rows, err := conn.Query(`SELECT id, username, password_hash, is_admin, must_change_password, created_at FROM users ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var users []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.name, &r.hash, &r.admin, &r.mustChange, &r.created); err != nil {
			t.Fatal(err)
		}
		users = append(users, r)
	}
	rows.Close()
	if len(users) != 2 || users[0].name != "admin" || users[1].name != "bob" {
		t.Fatalf("users = %+v (want admin before bob: v7 ids sort by created_at)", users)
	}
	if !users[0].admin || users[0].mustChange || users[0].hash != "h1" || !users[1].mustChange || users[1].hash != "h2" {
		t.Fatalf("columns not carried over: %+v", users)
	}
	for _, u := range users {
		if !uuidV7.MatchString(u.id) {
			t.Fatalf("id %q is not a UUIDv7", u.id)
		}
		created, _ := time.Parse("2006-01-02T15:04:05.000Z", u.created)
		ms := strings.ReplaceAll(u.id[:13], "-", "")
		if got := hexMillis(t, ms); got != created.UnixMilli() {
			t.Fatalf("id %s timestamp = %d, want created_at %d", u.id, got, created.UnixMilli())
		}
	}

	var bobSessions, orphans int
	conn.QueryRow(`SELECT COUNT(*) FROM sessions WHERE user_id = ?`, users[1].id).Scan(&bobSessions)
	conn.QueryRow(`SELECT COUNT(*) FROM sessions s LEFT JOIN users u ON u.id = s.user_id WHERE u.id IS NULL`).Scan(&orphans)
	if bobSessions != 2 || orphans != 0 {
		t.Fatalf("bob sessions = %d, orphans = %d", bobSessions, orphans)
	}

	// The foreign key now points at the renamed users table and still cascades.
	var ddl string
	conn.QueryRow(`SELECT sql FROM sqlite_master WHERE name = 'sessions'`).Scan(&ddl)
	if !strings.Contains(ddl, `REFERENCES "users"`) && !strings.Contains(ddl, "REFERENCES users") {
		t.Fatalf("sessions DDL = %s", ddl)
	}
	if _, err := conn.Exec(`DELETE FROM users WHERE id = ?`, users[1].id); err != nil {
		t.Fatal(err)
	}
	var left int
	conn.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&left)
	if left != 1 {
		t.Fatalf("sessions after deleting bob = %d, want 1", left)
	}

	// The schema still enforces one admin and case-insensitive usernames.
	for _, q := range []string{
		`INSERT INTO users (id, username, password_hash, is_admin, created_at) VALUES ('00000000-0000-7000-8000-000000000001', 'other', 'h', 1, 't')`,
		`INSERT INTO users (id, username, password_hash, created_at) VALUES ('00000000-0000-7000-8000-000000000002', 'ADMIN', 'h', 't')`,
		`INSERT INTO users (id, username, password_hash, created_at) VALUES ('42', 'short', 'h', 't')`,
	} {
		if _, err := conn.Exec(q); err == nil {
			t.Fatalf("expected constraint failure for %s", q)
		}
	}
	var fkProblems int
	conn.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&fkProblems)
	if fkProblems != 0 {
		t.Fatalf("foreign_key_check reports %d problems", fkProblems)
	}
}

func hexMillis(t *testing.T, s string) int64 {
	t.Helper()
	var v int64
	for _, c := range s {
		v <<= 4
		switch {
		case c >= '0' && c <= '9':
			v |= int64(c - '0')
		case c >= 'a' && c <= 'f':
			v |= int64(c-'a') + 10
		default:
			t.Fatalf("bad hex %q", s)
		}
	}
	return v
}
