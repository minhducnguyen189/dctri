package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/minhducnguyen189/dctri/internal/auth"
)

// LoginLimiter is the failed-login counter the handlers need. *auth.LoginLimiter implements it.
type LoginLimiter interface {
	Check(ctx context.Context, key string) (lockedUntil time.Time, locked bool, err error)
	// RecordFailure reports whether this failure started a lockout.
	RecordFailure(ctx context.Context, key string) (locked bool, err error)
	Reset(ctx context.Context, key string) error
}

const maxLoginBody = 4 << 10 // 4 KiB

// LoginInput is the POST /api/login request body.
type LoginInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type loginHandler struct{ deps Deps }

// login answers POST /api/login. Unknown usernames and wrong passwords get the
// same 401, and failures count towards a per-username lockout (429).
func (h *loginHandler) login(w http.ResponseWriter, r *http.Request) {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, errorBody("unsupported_media_type"))
		return
	}
	var in LoginInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLoginBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorBody("too_large"))
			return
		}
		writeJSON(w, http.StatusBadRequest, errorBody("bad_request"))
		return
	}

	fields := auth.FieldErrors{}
	if strings.TrimSpace(in.Username) == "" {
		fields["username"] = auth.MsgUsernameRequired
	}
	if in.Password == "" {
		fields["password"] = auth.MsgPasswordRequired
	}
	if len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation", "fields": fields})
		return
	}

	ctx := r.Context()
	key := auth.UsernameKey(in.Username)
	until, locked, err := h.deps.Limiter.Check(ctx, key)
	if err != nil {
		h.internal(w, "login: check lockout", err) // fail closed
		return
	}
	if locked {
		secs := int(math.Ceil(until.Sub(h.deps.Now()).Seconds()))
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "locked", "retryAfter": secs})
		return
	}

	user, ok, err := h.verify(ctx, in)
	if err != nil {
		h.internal(w, "login: verify", err)
		return
	}
	if !ok {
		startedLock, err := h.deps.Limiter.RecordFailure(ctx, key)
		if err != nil {
			h.internal(w, "login: record failure", err)
			return
		}
		h.deps.Logger.Info("login failed", "username_key", key)
		if startedLock {
			h.deps.Logger.Warn("login locked", "username_key", key, "minutes", int(auth.LockDuration/time.Minute))
		}
		writeJSON(w, http.StatusUnauthorized, errorBody("invalid_credentials"))
		return
	}

	if err := h.deps.Limiter.Reset(ctx, key); err != nil {
		h.internal(w, "login: reset failures", err)
		return
	}
	// Rotate: a session from an earlier cookie on this browser ends here.
	if c, err := r.Cookie(auth.SessionCookieName); err == nil && c.Value != "" {
		if err := h.deps.Sessions.Delete(ctx, c.Value); err != nil {
			h.internal(w, "login: delete old session", err)
			return
		}
	}
	token, sess, err := h.deps.Sessions.Create(ctx, user.ID)
	if err != nil {
		h.internal(w, "login: create session", err)
		return
	}
	auth.SetSessionCookie(w, r, token, sess.ExpiresAt, h.deps.CookieSecure)
	h.deps.Logger.Info("login succeeded", "username", user.Username)
	writeJSON(w, http.StatusOK, map[string]UserJSON{"user": userJSON(user)})
}

// verify checks the credentials. Unknown usernames still spend one hash
// verification, so timing doesn't reveal which accounts exist. Passwords
// longer than auth.MaxPasswordLen fail without hashing (no valid one is longer).
func (h *loginHandler) verify(ctx context.Context, in LoginInput) (auth.User, bool, error) {
	if utf8.RuneCountInString(in.Password) > auth.MaxPasswordLen {
		return auth.User{}, false, nil
	}
	user, hash, err := h.deps.Users.ByUsername(ctx, auth.NormalizeUsername(in.Username))
	if errors.Is(err, auth.ErrNoUser) {
		return auth.User{}, auth.VerifyDummy(in.Password), nil
	}
	if err != nil {
		return auth.User{}, false, err
	}
	ok, err := auth.VerifyPassword(hash, in.Password)
	if err != nil {
		return auth.User{}, false, err
	}
	return user, ok, nil
}

// session answers GET /api/session with the signed-in user.
func (h *loginHandler) session(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	writeJSON(w, http.StatusOK, map[string]UserJSON{"user": userJSON(u)})
}

// logout answers POST /api/logout: it deletes this session and the cookie.
func (h *loginHandler) logout(w http.ResponseWriter, r *http.Request) {
	token, _ := sessionToken(r.Context())
	if err := h.deps.Sessions.Delete(r.Context(), token); err != nil {
		// Keep the cookie so the UI can retry.
		h.internal(w, "logout: delete session", err)
		return
	}
	auth.ClearSessionCookie(w, r, h.deps.CookieSecure)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *loginHandler) internal(w http.ResponseWriter, msg string, err error) {
	h.deps.Logger.Error(msg, "err", err)
	writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
}

func userJSON(u auth.User) UserJSON {
	return UserJSON{ID: u.ID, Username: u.Username, IsAdmin: u.IsAdmin}
}
