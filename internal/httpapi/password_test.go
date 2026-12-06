package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/auth"
)

const newPass = "my very own password"

func changeBody(cur, next, confirm string) string {
	b, _ := json.Marshal(auth.ChangePasswordInput{CurrentPassword: cur, NewPassword: next, NewPasswordConfirm: confirm})
	return string(b)
}

func (e *authEnv) changePassword(token, cur, next string, mutate ...func(*http.Request)) int {
	return e.do(http.MethodPost, "/api/me/password", changeBody(cur, next, next), append([]func(*http.Request){withCookie(token)}, mutate...)...).Code
}

func fieldError(t *testing.T, body []byte, field string) string {
	t.Helper()
	var b struct{ Fields map[string]string }
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatal(err)
	}
	return b.Fields[field]
}

func TestChangePassword_OK_ClearsFlag(t *testing.T) {
	e := newAuthServer(t)
	token := e.createUser(t, "bob")
	if code := e.changePassword(token, userPass, newPass); code != http.StatusNoContent {
		t.Fatalf("change = %d", code)
	}
	// Same session keeps working and is no longer restricted.
	if rec := e.do(http.MethodGet, "/api/session", "", withCookie(token)); rec.Code != http.StatusOK ||
		mustChange(t, rec.Body.Bytes()) {
		t.Fatalf("session after change: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(http.MethodGet, "/api/nope", "", withCookie(token)); rec.Code != http.StatusNotFound {
		t.Fatalf("still restricted: %d", rec.Code)
	}
	if rec := e.login("bob", newPass); rec.Code != http.StatusOK {
		t.Fatalf("login with new password: %d", rec.Code)
	}
	if rec := e.login("bob", userPass); rec.Code != http.StatusUnauthorized {
		t.Fatalf("login with old password: %d", rec.Code)
	}
}

func mustChange(t *testing.T, body []byte) bool {
	t.Helper()
	var b struct{ User UserJSON }
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatal(err)
	}
	return b.User.MustChangePassword
}

func TestChangePassword_WrongCurrent_CountsFailure(t *testing.T) {
	e := newAuthServer(t)
	token := e.createUser(t, "bob")
	rec := e.do(http.MethodPost, "/api/me/password", changeBody("wrong password!", newPass, newPass), withCookie(token))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	if msg := fieldError(t, rec.Body.Bytes(), "currentPassword"); msg != "Current password is incorrect" {
		t.Fatalf("currentPassword = %q", msg)
	}
	if n := rows(t, e.conn, "login_failures"); n != 1 {
		t.Fatalf("login_failures = %d, want 1", n)
	}
}

func TestChangePassword_Locked429(t *testing.T) {
	e := newAuthServer(t)
	token := e.createUser(t, "bob")
	for i := 1; i <= 9; i++ {
		if code := e.changePassword(token, "wrong password!", newPass); code != http.StatusBadRequest {
			t.Fatalf("attempt %d = %d", i, code)
		}
	}
	// The 10th failure starts the lock and says so.
	rec := e.do(http.MethodPost, "/api/me/password", changeBody("wrong password!", newPass, newPass), withCookie(token))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("10th = %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	// Locked: even the right password is refused, and login is locked too.
	if code := e.changePassword(token, userPass, newPass); code != http.StatusTooManyRequests {
		t.Fatalf("right password while locked = %d", code)
	}
	if rec := e.login("bob", userPass); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("login while locked = %d", rec.Code)
	}
	e.clock.Advance(auth.LockDuration)
	if code := e.changePassword(token, userPass, newPass); code != http.StatusNoContent {
		t.Fatalf("after lock = %d", code)
	}
}

func TestChangePassword_SameAsCurrent400(t *testing.T) {
	e := newAuthServer(t)
	token := e.createUser(t, "bob")
	rec := e.do(http.MethodPost, "/api/me/password", changeBody(userPass, userPass, userPass), withCookie(token))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code = %d", rec.Code)
	}
	if msg := fieldError(t, rec.Body.Bytes(), "newPassword"); msg != "Choose a password different from the current one" {
		t.Fatalf("newPassword = %q", msg)
	}
}

func TestChangePassword_CrossOrigin403(t *testing.T) {
	e := newAuthServer(t)
	token := e.createUser(t, "bob")
	code := e.changePassword(token, userPass, newPass, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") })
	if code != http.StatusForbidden {
		t.Fatalf("code = %d", code)
	}
}

func TestChangePassword_AdminCanUse(t *testing.T) {
	e := newAuthServer(t)
	if code := e.changePassword(e.adminToken(t), adminPass, newPass); code != http.StatusNoContent {
		t.Fatalf("admin change = %d", code)
	}
}

// Story 006 AC 1: the session that changed the password keeps working; every
// other session of the user is signed out.
func TestChangePassword_OK_EndsOtherSessions(t *testing.T) {
	e := newAuthServer(t)
	e.createUser(t, "bob")
	e.clearFlag(t, "bob")
	a := sessionCookie(t, e.login("bob", userPass)).Value
	b := sessionCookie(t, e.login("bob", userPass)).Value
	admin := e.adminToken(t)

	if code := e.changePassword(a, userPass, newPass); code != http.StatusNoContent {
		t.Fatalf("change = %d", code)
	}
	if rec := e.do(http.MethodGet, "/api/session", "", withCookie(a)); rec.Code != http.StatusOK {
		t.Fatalf("current session = %d, want 200", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/api/session", "", withCookie(b)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("other session = %d, want 401", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/api/session", "", withCookie(admin)); rec.Code != http.StatusOK {
		t.Fatalf("another user's session = %d, want 200", rec.Code)
	}
}

// Story 006 AC 2: a wrong current password changes nothing, sessions included.
func TestChangePassword_WrongCurrent_KeepsOtherSessions(t *testing.T) {
	e := newAuthServer(t)
	e.createUser(t, "bob")
	e.clearFlag(t, "bob")
	a := sessionCookie(t, e.login("bob", userPass)).Value
	b := sessionCookie(t, e.login("bob", userPass)).Value

	if code := e.changePassword(a, "wrong password!", newPass); code != http.StatusBadRequest {
		t.Fatalf("change = %d, want 400", code)
	}
	if rec := e.do(http.MethodGet, "/api/session", "", withCookie(b)); rec.Code != http.StatusOK {
		t.Fatalf("other session = %d, want 200", rec.Code)
	}
	if rec := e.login("bob", userPass); rec.Code != http.StatusOK {
		t.Fatalf("old password = %d, want still valid", rec.Code)
	}
}

// Story 006 AC 3.
func TestChangePassword_TooShort400(t *testing.T) {
	e := newAuthServer(t)
	token := e.createUser(t, "bob")
	rec := e.do(http.MethodPost, "/api/me/password", changeBody(userPass, "short", "short"), withCookie(token))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code = %d", rec.Code)
	}
	if msg := fieldError(t, rec.Body.Bytes(), "newPassword"); msg != "Password must be at least 12 characters" {
		t.Fatalf("newPassword = %q", msg)
	}
	if rec := e.login("bob", userPass); rec.Code != http.StatusOK {
		t.Fatalf("old password = %d, want still valid", rec.Code)
	}
}
