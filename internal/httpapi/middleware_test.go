package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
)

// AC 3
func TestProtectedRoutesRequireSession(t *testing.T) {
	e := newAuthServer(t)
	routes := []struct{ method, path string }{
		{http.MethodGet, "/api/session"},
		{http.MethodPost, "/api/logout"},
		{http.MethodGet, "/api/nope"},
		{http.MethodDelete, "/api/users/1"},
		{http.MethodGet, "/api/runtime"},
	}
	expired := sessionCookie(t, e.login(adminName, adminPass)).Value
	e.clock.Advance(auth.SessionTTL)
	cases := map[string][]func(*http.Request){
		"no cookie":      nil,
		"bogus cookie":   {withCookie("bogus")},
		"expired cookie": {withCookie(expired)},
	}
	for name, mutate := range cases {
		for _, rt := range routes {
			rec := e.do(rt.method, rt.path, "", mutate...)
			if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "unauthenticated" {
				t.Errorf("%s %s %s: code=%d body=%s", name, rt.method, rt.path, rec.Code, rec.Body)
			}
			if name != "no cookie" {
				if c := sessionCookie(t, rec); c.MaxAge >= 0 {
					t.Errorf("%s %s %s: bad cookie not cleared", name, rt.method, rt.path)
				}
			}
		}
	}
}

func TestPublicRoutesStayOpen(t *testing.T) {
	e := newAuthServer(t)
	for _, rec := range []*httptest.ResponseRecorder{
		e.do(http.MethodGet, "/api/health", ""),
		e.do(http.MethodGet, "/api/setup", ""),
		e.do(http.MethodPost, "/api/setup", validBody),
		e.login(adminName, "wrong"),
	} {
		if rec.Code == http.StatusUnauthorized && errorCode(t, rec) == "unauthenticated" {
			t.Errorf("public route answered 401: %s", rec.Body)
		}
	}
}

func TestUnknownPathWithSessionIs404(t *testing.T) {
	e := newAuthServer(t)
	token := sessionCookie(t, e.login(adminName, adminPass)).Value
	rec := e.do(http.MethodGet, "/api/nope", "", withCookie(token))
	if rec.Code != http.StatusNotFound || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("code=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestSessionSlidingRefreshesCookie(t *testing.T) {
	e := newAuthServer(t)
	token := sessionCookie(t, e.login(adminName, adminPass)).Value

	e.clock.Advance(30 * time.Minute)
	if rec := e.do(http.MethodGet, "/api/session", "", withCookie(token)); len(rec.Result().Cookies()) != 0 {
		t.Fatal("cookie re-issued before the renew interval")
	}
	e.clock.Advance(31 * time.Minute)
	rec := e.do(http.MethodGet, "/api/session", "", withCookie(token))
	if c := sessionCookie(t, rec); c.Value != token || c.MaxAge != 604800 {
		t.Fatalf("refreshed cookie = %+v", c)
	}
}

func TestSameOrigin(t *testing.T) {
	e := newAuthServer(t)
	type hdrs map[string]string
	cases := []struct {
		name    string
		method  string
		headers hdrs
		blocked bool
	}{
		{"same-origin fetch", http.MethodPost, hdrs{"Sec-Fetch-Site": "same-origin"}, false},
		{"typed url", http.MethodPost, hdrs{"Sec-Fetch-Site": "none"}, false},
		{"cross-site", http.MethodPost, hdrs{"Sec-Fetch-Site": "cross-site"}, true},
		{"same-site subdomain", http.MethodPost, hdrs{"Sec-Fetch-Site": "same-site"}, true},
		{"origin matches host", http.MethodPost, hdrs{"Origin": "http://example.com"}, false},
		{"origin differs", http.MethodPost, hdrs{"Origin": "http://evil.test"}, true},
		{"origin null", http.MethodPost, hdrs{"Origin": "null"}, true},
		{"no headers (curl)", http.MethodPost, hdrs{}, false},
		{"cross-site GET allowed", http.MethodGet, hdrs{"Sec-Fetch-Site": "cross-site"}, false},
		{"cross-site DELETE", http.MethodDelete, hdrs{"Sec-Fetch-Site": "cross-site"}, true},
	}
	for _, tc := range cases {
		body := ""
		if tc.method == http.MethodPost {
			body = loginBody(adminName, "wrong")
		}
		rec := e.do(tc.method, "/api/login", body, func(r *http.Request) {
			r.Host = "example.com"
			for k, v := range tc.headers {
				r.Header.Set(k, v)
			}
		})
		blocked := rec.Code == http.StatusForbidden
		if blocked != tc.blocked {
			t.Errorf("%s: code=%d, blocked=%v want %v", tc.name, rec.Code, blocked, tc.blocked)
		}
	}
}
