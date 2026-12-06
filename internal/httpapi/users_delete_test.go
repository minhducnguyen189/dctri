package httpapi

import (
	"net/http"
	"testing"
)

// userID returns the id of the named account.
func (e *authEnv) userID(t *testing.T, name string) string {
	t.Helper()
	var id string
	if err := e.conn.QueryRow(`SELECT id FROM users WHERE username = ?`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func deletePath(id string) string { return "/api/users/" + id }

// AC 1
func TestUsersDelete_NoContent(t *testing.T) {
	e := newAuthServer(t)
	bobToken := e.createUser(t, "bob")
	e.clearFlag(t, "bob")
	admin := e.adminToken(t)

	rec := e.do(http.MethodDelete, deletePath(e.userID(t, "bob")), "", withCookie(admin))
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("delete: %d %q", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodGet, "/api/session", "", withCookie(bobToken)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bob's session after delete: %d", rec.Code)
	}
	users := decodeUsers(t, e.do(http.MethodGet, "/api/users", "", withCookie(admin)))
	if len(users) != 1 || users[0].Username != adminName {
		t.Fatalf("users after delete = %+v", users)
	}
	if rec := e.login("bob", userPass); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bob login after delete: %d", rec.Code)
	}
}

// AC 2
func TestUsersDelete_Self409(t *testing.T) {
	e := newAuthServer(t)
	rec := e.do(http.MethodDelete, deletePath(e.userID(t, adminName)), "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusConflict || errorCode(t, rec) != "cannot_delete_self" {
		t.Fatalf("self delete: %d %s", rec.Code, rec.Body)
	}
	if n := rows(t, e.conn, "users"); n != 1 {
		t.Fatalf("users = %d, want 1", n)
	}
}

func TestUsersDelete_NotFound404(t *testing.T) {
	e := newAuthServer(t)
	admin := e.adminToken(t)
	for _, path := range []string{
		"/api/users/01900000-0000-7000-8000-000000000000", // well-formed, no such user
		"/api/users/abc",
		"/api/users/1", // old integer ids are not ids any more
		"/api/users/01900000000070008000000000000000", // UUID without dashes
	} {
		rec := e.do(http.MethodDelete, path, "", withCookie(admin))
		if rec.Code != http.StatusNotFound || errorCode(t, rec) != "not_found" {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}

// AC 4
func TestUsersDelete_NonAdmin403(t *testing.T) {
	e := newAuthServer(t)
	alice := e.createUser(t, "alice")
	e.clearFlag(t, "alice")
	e.createUser(t, "bob")
	rec := e.do(http.MethodDelete, deletePath(e.userID(t, "bob")), "", withCookie(alice))
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "forbidden" {
		t.Fatalf("non-admin delete: %d %s", rec.Code, rec.Body)
	}
	if n := rows(t, e.conn, "users"); n != 3 {
		t.Fatalf("users = %d, want 3", n)
	}
}

func TestUsersDelete_SignedOut401(t *testing.T) {
	e := newAuthServer(t)
	if rec := e.do(http.MethodDelete, "/api/users/1", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed-out delete: %d", rec.Code)
	}
}

func TestUsersDelete_CrossOrigin403(t *testing.T) {
	e := newAuthServer(t)
	e.createUser(t, "bob")
	rec := e.do(http.MethodDelete, deletePath(e.userID(t, "bob")), "", withCookie(e.adminToken(t)),
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") })
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "cross_origin" {
		t.Fatalf("cross-origin delete: %d %s", rec.Code, rec.Body)
	}
	if n := rows(t, e.conn, "users"); n != 2 {
		t.Fatalf("users = %d, want 2", n)
	}
}

func TestUsersDelete_StoreError500(t *testing.T) {
	e := newAuthServer(t)
	e.createUser(t, "bob")
	admin := e.adminToken(t)
	if _, err := e.conn.Exec(`CREATE TRIGGER fail_delete BEFORE DELETE ON users BEGIN SELECT RAISE(ABORT, 'boom'); END`); err != nil {
		t.Fatal(err)
	}
	rec := e.do(http.MethodDelete, deletePath(e.userID(t, "bob")), "", withCookie(admin))
	if rec.Code != http.StatusInternalServerError || errorCode(t, rec) != "internal" {
		t.Fatalf("store error: %d %s", rec.Code, rec.Body)
	}
}
