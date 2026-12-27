package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/ids"
	"github.com/minhducnguyen189/dctri/internal/scan"
	"github.com/minhducnguyen189/dctri/internal/schedule"
)

const (
	adminName = "admin"
	adminPass = "correct horse battery"
)

type testClock struct{ t time.Time }

func (c *testClock) Now() time.Time          { return c.t }
func (c *testClock) Advance(d time.Duration) { c.t = c.t.Add(d) }

type authEnv struct {
	h     http.Handler
	conn  *sql.DB
	clock *testClock
	scans *scan.Queue
}

// newAuthServer returns a server whose database holds one admin
// (adminName / adminPass), with every store on a shared fake clock.
func newAuthServer(t *testing.T) *authEnv {
	t.Helper()
	return newAuthServerWith(t, fakeRuntime{info: dockerInfo})
}

// newAuthServerWith is newAuthServer with a chosen container runtime.
func newAuthServerWith(t *testing.T, rt engine.Runtime) *authEnv {
	t.Helper()
	return newAuthServerDeps(t, rt, nil)
}

// newAuthServerDeps is newAuthServerWith with a hook to adjust the Deps.
func newAuthServerDeps(t *testing.T, rt engine.Runtime, adjust func(*Deps)) *authEnv {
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
	c := &testClock{t: time.Now().UTC().Truncate(time.Second)}
	users := &auth.UserStore{DB: conn, Now: c.Now}
	hash, err := auth.HashPassword(adminPass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.CreateFirstAdmin(ctx, adminName, hash); err != nil {
		t.Fatal(err)
	}
	scans := scan.NewQueue(&scan.Store{DB: conn}, c.Now)
	d := Deps{
		DB: conn, Engine: rt, Version: "test",
		Users: users, Sessions: &auth.SessionStore{DB: conn, Now: c.Now}, Limiter: &auth.LoginLimiter{DB: conn, Now: c.Now},
		CookieSecure: auth.SecureAuto, Now: c.Now, Scans: scans,
		Schedules: schedule.New(conn, time.UTC, c.Now),
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if adjust != nil {
		adjust(&d)
	}
	h := NewServer(d)
	return &authEnv{h: h, conn: conn, clock: c, scans: scans}
}

func (e *authEnv) do(method, path, body string, mutate ...func(*http.Request)) *httptest.ResponseRecorder {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, m := range mutate {
		m(req)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func loginBody(user, pass string) string {
	b, _ := json.Marshal(LoginInput{Username: user, Password: pass})
	return string(b)
}

func (e *authEnv) login(user, pass string, mutate ...func(*http.Request)) *httptest.ResponseRecorder {
	return e.do(http.MethodPost, "/api/login", loginBody(user, pass), mutate...)
}

func withCookie(token string) func(*http.Request) {
	return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: token}) }
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookieName {
			return c
		}
	}
	t.Fatalf("no %s cookie in %v", auth.SessionCookieName, rec.Header()["Set-Cookie"])
	return nil
}

// AC 1
func TestLoginSuccessSetsCookie(t *testing.T) {
	e := newAuthServer(t)
	rec := e.login("Admin ", adminPass)
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body)
	}
	var body struct{ User UserJSON }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.User.Username != adminName || !body.User.IsAdmin || !ids.Valid(body.User.ID) {
		t.Fatalf("user = %+v", body.User)
	}
	c := sessionCookie(t, rec)
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge != 604800 || c.Secure {
		t.Fatalf("cookie = %+v", c)
	}
	var n int
	if err := e.conn.QueryRow(`SELECT COUNT(*) FROM sessions WHERE token_hash = ?`, auth.HashToken(c.Value)).Scan(&n); err != nil || n != 1 {
		t.Fatalf("session rows for cookie = %d, %v", n, err)
	}
	if rec := e.do(http.MethodGet, "/api/session", "", withCookie(c.Value)); rec.Code != http.StatusOK {
		t.Fatalf("GET /api/session with new cookie = %d", rec.Code)
	}
}

func TestLoginSecureBehindTLSProxy(t *testing.T) {
	e := newAuthServer(t)
	rec := e.login(adminName, adminPass, func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") })
	if c := sessionCookie(t, rec); !c.Secure {
		t.Fatal("cookie not Secure behind a TLS proxy")
	}
}

// AC 2
func TestLoginWrongPasswordAndUnknownUserLookAlike(t *testing.T) {
	e := newAuthServer(t)
	wrong := e.login(adminName, "not the password")
	unknown := e.login("nobody", adminPass)
	for name, rec := range map[string]*httptest.ResponseRecorder{"wrong password": wrong, "unknown user": unknown} {
		if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "invalid_credentials" {
			t.Errorf("%s: code=%d body=%s", name, rec.Code, rec.Body)
		}
		if len(rec.Result().Cookies()) != 0 {
			t.Errorf("%s: set a cookie", name)
		}
	}
	if wrong.Body.String() != unknown.Body.String() {
		t.Errorf("bodies differ: %q vs %q", wrong.Body, unknown.Body)
	}
}

func TestLoginOverlongPasswordFails(t *testing.T) {
	e := newAuthServer(t)
	if rec := e.login(adminName, strings.Repeat("a", auth.MaxPasswordLen+1)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d", rec.Code)
	}
}

// AC 5
func TestLockoutAfterTenFailures(t *testing.T) {
	e := newAuthServer(t)
	for i := 1; i <= auth.MaxFailures; i++ {
		if rec := e.login(adminName, "wrong"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: code=%d", i, rec.Code)
		}
	}
	rec := e.login(adminName, adminPass) // right password, still rejected
	if rec.Code != http.StatusTooManyRequests || errorCode(t, rec) != "locked" {
		t.Fatalf("11th attempt: code=%d body=%s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Retry-After"); got != "900" {
		t.Fatalf("Retry-After = %q, want 900", got)
	}
	var body struct{ RetryAfter int }
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.RetryAfter != 900 {
		t.Fatalf("retryAfter = %d", body.RetryAfter)
	}
	// Other usernames are unaffected.
	if rec := e.login("someone-else", "x"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("other user: code=%d", rec.Code)
	}
	e.clock.Advance(auth.LockDuration)
	if rec := e.login(adminName, adminPass); rec.Code != http.StatusOK {
		t.Fatalf("after 15 minutes: code=%d body=%s", rec.Code, rec.Body)
	}
}

func TestLockedAttemptsDontExtendLock(t *testing.T) {
	e := newAuthServer(t)
	for i := 0; i < auth.MaxFailures; i++ {
		e.login(adminName, "wrong")
	}
	e.clock.Advance(10 * time.Minute)
	for i := 0; i < 5; i++ {
		e.login(adminName, "wrong")
	}
	e.clock.Advance(5 * time.Minute)
	if rec := e.login(adminName, adminPass); rec.Code != http.StatusOK {
		t.Fatalf("lock was extended: code=%d", rec.Code)
	}
}

func TestLoginSuccessResetsFailures(t *testing.T) {
	e := newAuthServer(t)
	for i := 0; i < auth.MaxFailures-1; i++ {
		e.login(adminName, "wrong")
	}
	if rec := e.login(adminName, adminPass); rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
	if rec := e.login(adminName, "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("one failure after a reset: code=%d", rec.Code)
	}
	if rec := e.login(adminName, adminPass); rec.Code != http.StatusOK {
		t.Fatalf("locked after a reset: code=%d", rec.Code)
	}
}

func TestLoginRotatesExistingSession(t *testing.T) {
	e := newAuthServer(t)
	old := sessionCookie(t, e.login(adminName, adminPass)).Value
	fresh := sessionCookie(t, e.login(adminName, adminPass, withCookie(old))).Value
	if old == fresh {
		t.Fatal("token not rotated")
	}
	if rec := e.do(http.MethodGet, "/api/session", "", withCookie(old)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old session still valid: %d", rec.Code)
	}
}

func TestLoginValidation(t *testing.T) {
	e := newAuthServer(t)
	rec := e.login("  ", "")
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "validation" {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body)
	}
	var body struct{ Fields map[string]string }
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Fields["username"] != auth.MsgUsernameRequired || body.Fields["password"] != auth.MsgPasswordRequired {
		t.Fatalf("fields = %v", body.Fields)
	}
	if n := rows(t, e.conn, "login_failures"); n != 0 {
		t.Fatalf("validation errors counted as failures: %d", n)
	}
}

func TestLoginRejectsNonJSON(t *testing.T) {
	e := newAuthServer(t)
	rec := e.do(http.MethodPost, "/api/login", "username=admin", func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("code = %d", rec.Code)
	}
}

func TestLoginBodyTooLargeAndUnknownField(t *testing.T) {
	e := newAuthServer(t)
	big := `{"username":"admin","password":"` + strings.Repeat("a", maxLoginBody) + `"}`
	if rec := e.do(http.MethodPost, "/api/login", big); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("too large: code = %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/api/login", `{"username":"a","password":"b","x":1}`); rec.Code != http.StatusBadRequest || errorCode(t, rec) != "bad_request" {
		t.Fatalf("unknown field: code = %d", rec.Code)
	}
}

// AC 4
func TestLogoutDeletesSession(t *testing.T) {
	e := newAuthServer(t)
	token := sessionCookie(t, e.login(adminName, adminPass)).Value
	rec := e.do(http.MethodPost, "/api/logout", "", withCookie(token))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body)
	}
	if c := sessionCookie(t, rec); c.Value != "" || c.MaxAge >= 0 {
		t.Fatalf("cookie not cleared: %+v", c)
	}
	if n := rows(t, e.conn, "sessions"); n != 0 {
		t.Fatalf("%d session rows left", n)
	}
	if rec := e.do(http.MethodGet, "/api/session", "", withCookie(token)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("session still valid after logout: %d", rec.Code)
	}
}

func TestGetSessionReturnsUser(t *testing.T) {
	e := newAuthServer(t)
	token := sessionCookie(t, e.login(adminName, adminPass)).Value
	rec := e.do(http.MethodGet, "/api/session", "", withCookie(token))
	var body struct{ User UserJSON }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.User.Username != adminName {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body)
	}
}

// Attempts sent at the same time must not all pass the lockout check before
// any of them is counted (story 003 AC 5).
func TestLockoutHoldsForConcurrentAttempts(t *testing.T) {
	const attempts = 40
	post := map[string]func(e *authEnv, token string) int{
		"login": func(e *authEnv, _ string) int { return e.login(adminName, "wrong password").Code },
		"change password": func(e *authEnv, token string) int {
			return e.changePassword(token, "wrong password", "a brand new password")
		},
	}
	for name, attempt := range post {
		t.Run(name, func(t *testing.T) {
			e := newAuthServer(t)
			token := sessionCookie(t, e.login(adminName, adminPass)).Value
			codes := make(chan int, attempts)
			for range attempts {
				go func() { codes <- attempt(e, token) }()
			}
			refused := 0
			for range attempts {
				if <-codes == http.StatusTooManyRequests {
					refused++
				}
			}
			// The password form already answers 429 to the attempt that locks.
			if guessed := attempts - refused; guessed > auth.MaxFailures || guessed < auth.MaxFailures-1 {
				t.Errorf("%d of %d attempts were checked, want at most %d", guessed, attempts, auth.MaxFailures)
			}
		})
	}
}
