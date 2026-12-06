package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/minhducnguyen189/dctri/internal/auth"
)

type tokenKey struct{}

// sessionToken returns the raw session token requireSession stored.
func sessionToken(ctx context.Context) (string, bool) {
	t, ok := ctx.Value(tokenKey{}).(string)
	return t, ok
}

// requireSession lets a request through only with a live session cookie. It
// answers 401 otherwise, clearing a cookie that names no live session, and
// re-issues the cookie when Lookup slid the session's expiry.
func requireSession(d Deps, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(auth.SessionCookieName)
		if err != nil || c.Value == "" {
			writeJSON(w, http.StatusUnauthorized, errorBody("unauthenticated"))
			return
		}
		sess, user, refreshed, err := d.Sessions.Lookup(r.Context(), c.Value)
		if errors.Is(err, auth.ErrNoSession) {
			auth.ClearSessionCookie(w, r, d.CookieSecure)
			writeJSON(w, http.StatusUnauthorized, errorBody("unauthenticated"))
			return
		}
		if err != nil {
			d.Logger.Error("session lookup", "err", err)
			writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
			return
		}
		if refreshed {
			auth.SetSessionCookie(w, r, c.Value, sess.ExpiresAt, d.CookieSecure)
		}
		ctx := auth.WithUser(r.Context(), user)
		ctx = context.WithValue(ctx, tokenKey{}, c.Value)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// sameOrigin rejects cross-site write requests to the API (CSRF). Browsers
// send Sec-Fetch-Site; older ones are checked by Origin against Host.
// Requests with neither header (curl, scripts) aren't a CSRF vector.
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isWrite(r.Method) && strings.HasPrefix(r.URL.Path, "/api/") && crossOrigin(r) {
			writeJSON(w, http.StatusForbidden, errorBody("cross_origin"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isWrite(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

func crossOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site != "same-origin" && site != "none"
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		return err != nil || !strings.EqualFold(u.Host, r.Host)
	}
	return false
}
