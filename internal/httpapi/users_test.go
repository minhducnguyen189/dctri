package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/auth"
)

const userPass = "initial password"

func createUserBody(user, pass, confirm string) string {
	b, _ := json.Marshal(auth.CreateUserInput{Username: user, Password: pass, PasswordConfirm: confirm})
	return string(b)
}

// adminToken signs in as the seeded admin and returns the session token.
func (e *authEnv) adminToken(t *testing.T) string {
	t.Helper()
	return sessionCookie(t, e.login(adminName, adminPass)).Value
}

// createUser creates a regular user through the API as the admin and returns
// a session token for that user (still flagged MustChangePassword).
func (e *authEnv) createUser(t *testing.T, name string) string {
	t.Helper()
	rec := e.do(http.MethodPost, "/api/users", createUserBody(name, userPass, userPass), withCookie(e.adminToken(t)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %s: %d %s", name, rec.Code, rec.Body)
	}
	return sessionCookie(t, e.login(name, userPass)).Value
}

// clearFlag marks a user as having chosen their own password.
func (e *authEnv) clearFlag(t *testing.T, name string) {
	t.Helper()
	if _, err := e.conn.Exec(`UPDATE users SET must_change_password = 0 WHERE username = ?`, name); err != nil {
		t.Fatal(err)
	}
}

func decodeUsers(t *testing.T, rec *httptest.ResponseRecorder) []UserRowJSON {
	t.Helper()
	var body struct{ Users []UserRowJSON }
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body.Users
}

// AC 1
func TestUsersList_Admin(t *testing.T) {
	e := newAuthServer(t)
	e.createUser(t, "alice")
	rec := e.do(http.MethodGet, "/api/users", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	users := decodeUsers(t, rec)
	if len(users) != 2 || users[0].Username != adminName || !users[0].IsAdmin || users[0].MustChangePassword {
		t.Fatalf("users = %+v", users)
	}
	if users[1].Username != "alice" || users[1].IsAdmin || !users[1].MustChangePassword {
		t.Fatalf("alice = %+v", users[1])
	}
	if !strings.HasSuffix(users[1].CreatedAt, "Z") || len(users[1].CreatedAt) != len("2026-12-06T10:00:00.000Z") {
		t.Fatalf("createdAt = %q", users[1].CreatedAt)
	}
}

// AC 2
func TestUsersCreate_Created(t *testing.T) {
	e := newAuthServer(t)
	rec := e.do(http.MethodPost, "/api/users", createUserBody("  bob  ", userPass, userPass), withCookie(e.adminToken(t)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	var body struct{ User UserRowJSON }
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.User.Username != "bob" || body.User.IsAdmin || !body.User.MustChangePassword {
		t.Fatalf("user = %+v", body.User)
	}
	login := e.login("bob", userPass)
	if login.Code != http.StatusOK {
		t.Fatalf("bob login = %d %s", login.Code, login.Body)
	}
	if !strings.Contains(login.Body.String(), `"mustChangePassword":true`) {
		t.Fatalf("login body = %s", login.Body)
	}
}

func TestUsersCreate_Validation(t *testing.T) {
	e := newAuthServer(t)
	rec := e.do(http.MethodPost, "/api/users", createUserBody("b", "short", "nope"), withCookie(e.adminToken(t)))
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "validation" {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	if n := rows(t, e.conn, "users"); n != 1 {
		t.Fatalf("users = %d, want 1", n)
	}
}

// AC 3
func TestUsersCreate_Taken409(t *testing.T) {
	e := newAuthServer(t)
	e.createUser(t, "alice")
	rec := e.do(http.MethodPost, "/api/users", createUserBody("Alice", userPass, userPass), withCookie(e.adminToken(t)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Error  string
		Fields map[string]string
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error != "username_taken" || body.Fields["username"] != "Username already taken" {
		t.Fatalf("body = %+v", body)
	}
	if n := rows(t, e.conn, "users"); n != 2 {
		t.Fatalf("users = %d, want 2", n)
	}
}

func TestUsersCreate_RequiresJSON(t *testing.T) {
	e := newAuthServer(t)
	rec := e.do(http.MethodPost, "/api/users", "", withCookie(e.adminToken(t)), func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("code = %d", rec.Code)
	}
}

// AC 4
func TestUsersEndpoints_NonAdmin403(t *testing.T) {
	e := newAuthServer(t)
	token := e.createUser(t, "alice")
	e.clearFlag(t, "alice")
	for _, rt := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/users", ""},
		{http.MethodPost, "/api/users", createUserBody("mallory", userPass, userPass)},
	} {
		rec := e.do(rt.method, rt.path, rt.body, withCookie(token))
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "forbidden" {
			t.Errorf("%s %s: %d %s", rt.method, rt.path, rec.Code, rec.Body)
		}
	}
	if n := rows(t, e.conn, "users"); n != 2 {
		t.Fatalf("users = %d, want 2", n)
	}
}

func TestUsersEndpoints_SignedOut401(t *testing.T) {
	e := newAuthServer(t)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		rec := e.do(method, "/api/users", createUserBody("x", userPass, userPass))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d", method, rec.Code)
		}
	}
}

func TestRequirePasswordChanged_Matrix(t *testing.T) {
	e := newAuthServer(t)
	flagged := e.createUser(t, "bob")
	ok := map[string]int{
		"GET /api/session": http.StatusOK,
	}
	blocked := []struct{ method, path string }{
		{http.MethodGet, "/api/users"},
		{http.MethodPost, "/api/users"},
		{http.MethodGet, "/api/nope"},
		{http.MethodDelete, "/api/users/1"},
	}
	for route, want := range ok {
		parts := strings.SplitN(route, " ", 2)
		if rec := e.do(parts[0], parts[1], "", withCookie(flagged)); rec.Code != want {
			t.Errorf("%s: %d, want %d", route, rec.Code, want)
		}
	}
	for _, rt := range blocked {
		rec := e.do(rt.method, rt.path, "", withCookie(flagged))
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "password_change_required" {
			t.Errorf("%s %s: %d %s", rt.method, rt.path, rec.Code, rec.Body)
		}
	}
	// Changing the password is allowed (validation error proves it was routed).
	if rec := e.do(http.MethodPost, "/api/me/password", `{}`, withCookie(flagged)); rec.Code != http.StatusBadRequest {
		t.Errorf("POST /api/me/password: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodPost, "/api/logout", "", withCookie(flagged)); rec.Code != http.StatusNoContent {
		t.Errorf("POST /api/logout: %d", rec.Code)
	}

	// Once the flag is cleared, the same user reaches ordinary routes.
	other := e.createUser(t, "carol")
	e.clearFlag(t, "carol")
	if rec := e.do(http.MethodGet, "/api/nope", "", withCookie(other)); rec.Code != http.StatusNotFound {
		t.Errorf("unflagged GET /api/nope: %d", rec.Code)
	}
}
