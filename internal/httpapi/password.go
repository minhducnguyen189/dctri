package httpapi

import (
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/minhducnguyen189/dctri/internal/auth"
)

const maxPasswordBody = 4 << 10 // 4 KiB

type passwordHandler struct{ deps Deps }

// change answers POST /api/me/password for the signed-in user. A wrong current
// password counts as a failed login for that username, so a stolen session
// can't be used to guess the password, and the lockout covers both forms.
// Every other session of the user is ended; this one stays signed in.
func (h *passwordHandler) change(w http.ResponseWriter, r *http.Request) {
	var in auth.ChangePasswordInput
	if !decodeJSON(w, r, maxPasswordBody, &in) {
		return
	}
	if fields := auth.ValidatePasswordChange(in); len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation", "fields": fields})
		return
	}

	ctx := r.Context()
	user, _ := auth.UserFrom(ctx)
	key := auth.UsernameKey(user.Username)
	release, err := h.deps.Limiter.Acquire(ctx, key)
	if err != nil {
		return // the client is gone
	}
	defer release()
	until, locked, err := h.deps.Limiter.Check(ctx, key)
	if err != nil {
		h.internal(w, "change password: check lockout", err) // fail closed
		return
	}
	if locked {
		writeLocked(w, until, h.deps.Now())
		return
	}

	ok, err := h.verifyCurrent(r, user.ID, in.CurrentPassword)
	if err != nil {
		h.internal(w, "change password: verify", err)
		return
	}
	if !ok {
		startedLock, err := h.deps.Limiter.RecordFailure(ctx, key)
		if err != nil {
			h.internal(w, "change password: record failure", err)
			return
		}
		h.deps.Logger.Info("password change: wrong current password", "username", user.Username)
		if startedLock {
			h.deps.Logger.Warn("login locked", "username_key", key, "minutes", int(auth.LockDuration/time.Minute))
			until, _, err := h.deps.Limiter.Check(ctx, key)
			if err != nil {
				h.internal(w, "change password: check lockout", err)
				return
			}
			writeLocked(w, until, h.deps.Now())
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  "validation",
			"fields": auth.FieldErrors{"currentPassword": auth.MsgCurrentPasswordWrong},
		})
		return
	}

	hash, err := auth.HashPassword(in.NewPassword)
	if err != nil {
		h.internal(w, "change password: hash", err)
		return
	}
	token, _ := sessionToken(ctx) // always set behind requireSession
	ended, err := h.deps.Users.ChangePassword(ctx, user.ID, hash, auth.HashToken(token))
	if err != nil {
		h.internal(w, "change password: store", err)
		return
	}
	if err := h.deps.Limiter.Reset(ctx, key); err != nil {
		// The password is already changed; a stale failure count is harmless.
		h.deps.Logger.Error("change password: reset failures", "err", err)
	}
	h.deps.Logger.Info("password changed", "username", user.Username, "other_sessions_ended", ended)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *passwordHandler) verifyCurrent(r *http.Request, userID string, password string) (bool, error) {
	if utf8.RuneCountInString(password) > auth.MaxPasswordLen {
		return false, nil // no stored password is longer; don't spend a hash on it
	}
	hash, err := h.deps.Users.PasswordHash(r.Context(), userID)
	if err != nil {
		return false, err
	}
	return auth.VerifyPassword(hash, password)
}

func (h *passwordHandler) internal(w http.ResponseWriter, msg string, err error) {
	h.deps.Logger.Error(msg, "err", err)
	writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
}
