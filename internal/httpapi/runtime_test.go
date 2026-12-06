package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

func decodeRuntime(t *testing.T, body []byte) RuntimeInfo {
	t.Helper()
	var info RuntimeInfo
	if err := json.Unmarshal(body, &info); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return info
}

func TestRuntime_Docker(t *testing.T) {
	e := newAuthServerWith(t, dockerReady)
	rec := e.do(http.MethodGet, "/api/runtime", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	if got := decodeRuntime(t, rec.Body.Bytes()); got != (RuntimeInfo{Runtime: "docker", Version: "27.3.1"}) {
		t.Errorf("body = %+v", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
}

func TestRuntime_Podman(t *testing.T) {
	e := newAuthServerWith(t, fakeRuntime{info: podmanInfo})
	rec := e.do(http.MethodGet, "/api/runtime", "", withCookie(e.adminToken(t)))
	if got := decodeRuntime(t, rec.Body.Bytes()); rec.Code != http.StatusOK || got != (RuntimeInfo{Runtime: "podman", Version: "5.2.0"}) {
		t.Errorf("code = %d body = %+v", rec.Code, got)
	}
}

// AC 4, 5: the contract the browser's runtime interceptor relies on.
func TestRuntime_Unavailable503(t *testing.T) {
	e := newAuthServerWith(t, noRuntime)
	rec := e.do(http.MethodGet, "/api/runtime", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != "runtime_unavailable" {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestRuntime_OtherError500(t *testing.T) {
	e := newAuthServerWith(t, fakeRuntime{err: errors.New("boom")})
	rec := e.do(http.MethodGet, "/api/runtime", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusInternalServerError || errorCode(t, rec) != "internal" {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestRuntime_SignedOut401(t *testing.T) {
	e := newAuthServer(t)
	rec := e.do(http.MethodGet, "/api/runtime", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d", rec.Code)
	}
}

func TestRuntime_MustChangePassword403(t *testing.T) {
	e := newAuthServer(t)
	token := e.createUser(t, "alice")
	rec := e.do(http.MethodGet, "/api/runtime", "", withCookie(token))
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "password_change_required" {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestRuntime_RegularUserAllowed(t *testing.T) {
	e := newAuthServer(t)
	token := e.createUser(t, "alice")
	e.clearFlag(t, "alice")
	rec := e.do(http.MethodGet, "/api/runtime", "", withCookie(token))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}
