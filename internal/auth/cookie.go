package auth

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// SessionCookieName is the name of the session cookie.
const SessionCookieName = "dctri_session"

// CookieSecureMode decides when the session cookie gets the Secure flag.
type CookieSecureMode string

const (
	// SecureAuto sets Secure when the request came over TLS, directly or via
	// a proxy that sends X-Forwarded-Proto: https.
	SecureAuto   CookieSecureMode = "auto"
	SecureAlways CookieSecureMode = "true"
	SecureNever  CookieSecureMode = "false"
)

// ParseCookieSecureMode parses DCTRI_COOKIE_SECURE (auto | true | false).
func ParseCookieSecureMode(s string) (CookieSecureMode, error) {
	switch m := CookieSecureMode(strings.ToLower(strings.TrimSpace(s))); m {
	case SecureAuto, SecureAlways, SecureNever:
		return m, nil
	}
	return "", fmt.Errorf("want auto, true or false, got %q", s)
}

// SetSessionCookie writes the HttpOnly, SameSite=Lax session cookie.
func SetSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time, mode CookieSecureMode) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(SessionTTL / time.Second),
		HttpOnly: true,
		Secure:   secure(r, mode),
		SameSite: http.SameSiteLaxMode,
	})
}

func secure(r *http.Request, mode CookieSecureMode) bool {
	switch mode {
	case SecureAlways:
		return true
	case SecureNever:
		return false
	}
	// Trusting the header unverified is safe here: it can only switch Secure
	// on, which at worst stops that client's cookie over plain HTTP.
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// ClearSessionCookie tells the browser to drop the session cookie.
func ClearSessionCookie(w http.ResponseWriter, r *http.Request, mode CookieSecureMode) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1, // sent as Max-Age=0
		HttpOnly: true,
		Secure:   secure(r, mode),
		SameSite: http.SameSiteLaxMode,
	})
}
