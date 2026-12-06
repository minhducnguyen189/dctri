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
	"sync"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/engine"
)

const validBody = `{"username":"admin","password":"twelve chars","passwordConfirm":"twelve chars"}`

func newSetupServer(t *testing.T) (http.Handler, *sql.DB) {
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
	h := NewServer(Deps{
		DB: conn, Engine: fakeProber{status: engine.Available}, Version: "test",
		Users: &auth.UserStore{DB: conn}, Sessions: &auth.SessionStore{DB: conn}, Limiter: &auth.LoginLimiter{DB: conn},
		CookieSecure: auth.SecureAuto,
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return h, conn
}

func postSetup(h http.Handler, body string, mutate ...func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/setup", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for _, m := range mutate {
		m(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func getSetup(t *testing.T, h http.Handler) SetupStatus {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/setup", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/setup code = %d", rec.Code)
	}
	var s SetupStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func rows(t *testing.T, conn *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var b struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return b.Error
}

func TestGetSetupRequired(t *testing.T) {
	h, _ := newSetupServer(t)
	if !getSetup(t, h).Required {
		t.Fatal("required = false on a fresh install")
	}
}

func TestGetSetupNotRequired(t *testing.T) {
	h, _ := newSetupServer(t)
	if rec := postSetup(h, validBody); rec.Code != http.StatusCreated {
		t.Fatalf("setup code = %d", rec.Code)
	}
	if getSetup(t, h).Required {
		t.Fatal("required = true after setup")
	}
}

func TestPostSetupCreatesAdminAndSession(t *testing.T) {
	h, conn := newSetupServer(t)
	rec := postSetup(h, `{"username":"  admin  ","password":"twelve chars","passwordConfirm":"twelve chars"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
	var body struct{ User UserJSON }
	json.Unmarshal(rec.Body.Bytes(), &body)
	if !auth.ValidID(body.User.ID) || body.User.Username != "admin" || !body.User.IsAdmin {
		t.Fatalf("body = %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), "argon2") || strings.Contains(rec.Body.String(), "password") {
		t.Fatalf("response leaks password data: %s", rec.Body)
	}

	cs := rec.Result().Cookies()
	if len(cs) != 1 {
		t.Fatalf("cookies = %v", cs)
	}
	c := cs[0]
	if c.Name != "dctri_session" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge != 604800 || c.Secure {
		t.Fatalf("cookie = %+v", c)
	}

	var admin int
	var hash string
	conn.QueryRow(`SELECT is_admin, password_hash FROM users WHERE id = ?`, body.User.ID).Scan(&admin, &hash)
	if admin != 1 {
		t.Fatal("is_admin != 1")
	}
	if ok, err := auth.VerifyPassword(hash, "twelve chars"); err != nil || !ok {
		t.Fatalf("stored hash does not verify: %v %v", ok, err)
	}
	var userID string
	if err := conn.QueryRow(`SELECT user_id FROM sessions WHERE token_hash = ?`, auth.HashToken(c.Value)).Scan(&userID); err != nil {
		t.Fatalf("no session row for cookie: %v", err)
	}
	if userID != body.User.ID {
		t.Fatalf("session user = %s", userID)
	}
}

func TestPostSetupShortPassword(t *testing.T) {
	h, conn := newSetupServer(t)
	rec := postSetup(h, `{"username":"admin","password":"elevenchars","passwordConfirm":"elevenchars"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code = %d", rec.Code)
	}
	var b struct {
		Error  string
		Fields map[string]string
	}
	json.Unmarshal(rec.Body.Bytes(), &b)
	if b.Error != "validation" || b.Fields["password"] != auth.MsgPasswordTooShort {
		t.Fatalf("body = %s", rec.Body)
	}
	if rows(t, conn, "users") != 0 || len(rec.Result().Cookies()) != 0 {
		t.Fatal("account or cookie created on validation error")
	}
}

func TestPostSetupMismatch(t *testing.T) {
	h, conn := newSetupServer(t)
	rec := postSetup(h, `{"username":"admin","password":"twelve chars","passwordConfirm":"twelve chars!"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), auth.MsgConfirmMismatch) {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
	if rows(t, conn, "users") != 0 {
		t.Fatal("account created on mismatch")
	}
}

func TestPostSetupAfterAdminExists(t *testing.T) {
	h, conn := newSetupServer(t)
	postSetup(h, validBody)
	rec := postSetup(h, `{"username":"other","password":"another password","passwordConfirm":"another password"}`)
	if rec.Code != http.StatusConflict || errorCode(t, rec) != "already_set_up" {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
	// 409 wins even over an invalid body: setup is closed.
	if rec := postSetup(h, `{}`); rec.Code != http.StatusConflict {
		t.Fatalf("invalid body after setup: code = %d", rec.Code)
	}
	if rows(t, conn, "users") != 1 {
		t.Fatal("second user created")
	}
}

func TestPostSetupConcurrent(t *testing.T) {
	h, conn := newSetupServer(t)
	const n = 20
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = postSetup(h, validBody).Code
		}()
	}
	wg.Wait()
	created, conflict := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			conflict++
		default:
			t.Errorf("unexpected status %d", c)
		}
	}
	if created != 1 || conflict != n-1 || rows(t, conn, "users") != 1 || rows(t, conn, "sessions") != 1 {
		t.Fatalf("created=%d conflict=%d users=%d sessions=%d", created, conflict, rows(t, conn, "users"), rows(t, conn, "sessions"))
	}
}

func TestPostSetupRejectsNonJSON(t *testing.T) {
	h, conn := newSetupServer(t)
	rec := postSetup(h, "username=admin&password=twelve+chars", func(r *http.Request) {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	})
	if rec.Code != http.StatusUnsupportedMediaType || rows(t, conn, "users") != 0 {
		t.Fatalf("code = %d", rec.Code)
	}
	if rec := postSetup(h, validBody, func(r *http.Request) {
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
	}); rec.Code != http.StatusCreated {
		t.Fatalf("JSON with charset: code = %d", rec.Code)
	}
}

func TestPostSetupBodyTooLarge(t *testing.T) {
	h, conn := newSetupServer(t)
	big := `{"username":"admin","password":"` + strings.Repeat("x", 5000) + `","passwordConfirm":"x"}`
	if rec := postSetup(h, big); rec.Code != http.StatusRequestEntityTooLarge || rows(t, conn, "users") != 0 {
		t.Fatalf("code = %d", rec.Code)
	}
}

func TestPostSetupUnknownField(t *testing.T) {
	h, _ := newSetupServer(t)
	for _, body := range []string{
		`{"username":"admin","password":"twelve chars","passwordConfirm":"twelve chars","isAdmin":false}`,
		`{not json`,
	} {
		rec := postSetup(h, body)
		if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "bad_request" {
			t.Fatalf("%s: code = %d body = %s", body, rec.Code, rec.Body)
		}
	}
}

func TestPostSetupSecureBehindTLSProxy(t *testing.T) {
	h, _ := newSetupServer(t)
	rec := postSetup(h, validBody, func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") })
	if cs := rec.Result().Cookies(); len(cs) != 1 || !cs[0].Secure {
		t.Fatalf("cookies = %+v", cs)
	}
}

func TestGetSetupDBError(t *testing.T) {
	h, conn := newSetupServer(t)
	conn.Close()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/setup", nil))
	if rec.Code != http.StatusInternalServerError || errorCode(t, rec) != "internal" {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}
