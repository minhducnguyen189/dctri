package auth

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func cookieFor(t *testing.T, r *http.Request, mode CookieSecureMode) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	SetSessionCookie(rec, r, "tok", time.Now().Add(SessionTTL), mode)
	cs := rec.Result().Cookies()
	if len(cs) != 1 {
		t.Fatalf("cookies = %v", cs)
	}
	return cs[0]
}

func TestSessionCookieAttributes(t *testing.T) {
	c := cookieFor(t, httptest.NewRequest(http.MethodPost, "/api/setup", nil), SecureAuto)
	if c.Name != "dctri_session" || c.Value != "tok" || c.Path != "/" || !c.HttpOnly ||
		c.SameSite != http.SameSiteLaxMode || c.MaxAge != 604800 || c.Secure {
		t.Fatalf("cookie = %+v", c)
	}
}

func TestCookieSecureAuto(t *testing.T) {
	plain := httptest.NewRequest(http.MethodPost, "/", nil)
	if cookieFor(t, plain, SecureAuto).Secure {
		t.Error("plain HTTP: Secure set")
	}
	proxied := httptest.NewRequest(http.MethodPost, "/", nil)
	proxied.Header.Set("X-Forwarded-Proto", "https")
	if !cookieFor(t, proxied, SecureAuto).Secure {
		t.Error("X-Forwarded-Proto https: Secure not set")
	}
	direct := httptest.NewRequest(http.MethodPost, "/", nil)
	direct.TLS = &tls.ConnectionState{}
	if !cookieFor(t, direct, SecureAuto).Secure {
		t.Error("TLS: Secure not set")
	}
}

func TestCookieSecureForced(t *testing.T) {
	plain := httptest.NewRequest(http.MethodPost, "/", nil)
	if !cookieFor(t, plain, SecureAlways).Secure {
		t.Error("true: Secure not set")
	}
	proxied := httptest.NewRequest(http.MethodPost, "/", nil)
	proxied.Header.Set("X-Forwarded-Proto", "https")
	if cookieFor(t, proxied, SecureNever).Secure {
		t.Error("false: Secure set")
	}
}

func TestParseCookieSecureMode(t *testing.T) {
	for in, want := range map[string]CookieSecureMode{"auto": SecureAuto, "TRUE": SecureAlways, " false ": SecureNever} {
		if got, err := ParseCookieSecureMode(in); err != nil || got != want {
			t.Errorf("Parse(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ParseCookieSecureMode("yes"); err == nil {
		t.Error("Parse(yes): expected error")
	}
}

func TestClearSessionCookie(t *testing.T) {
	w := httptest.NewRecorder()
	ClearSessionCookie(w, httptest.NewRequest("POST", "/api/logout", nil), SecureNever)
	got := w.Header().Get("Set-Cookie")
	for _, want := range []string{SessionCookieName + "=;", "Max-Age=0", "HttpOnly", "SameSite=Lax", "Path=/"} {
		if !strings.Contains(got, want) {
			t.Errorf("Set-Cookie %q lacks %q", got, want)
		}
	}
}
