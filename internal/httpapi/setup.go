package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"

	"github.com/minhducnguyen189/dctri/internal/auth"
)

// UserStore is the user persistence the handlers need. *auth.UserStore implements it.
type UserStore interface {
	Any(ctx context.Context) (bool, error)
	CreateFirstAdmin(ctx context.Context, username, passwordHash string) (auth.User, error)
	// ByUsername returns auth.ErrNoUser when no account has this username.
	ByUsername(ctx context.Context, username string) (u auth.User, passwordHash string, err error)
}

// SessionStore is the session persistence the handlers need. *auth.SessionStore implements it.
type SessionStore interface {
	Create(ctx context.Context, userID int64) (token string, s auth.Session, err error)
	// Lookup returns auth.ErrNoSession for an unknown or expired token.
	Lookup(ctx context.Context, token string) (s auth.Session, u auth.User, refreshed bool, err error)
	Delete(ctx context.Context, token string) error
}

const maxSetupBody = 4 << 10 // 4 KiB

// SetupStatus is the GET /api/setup response body.
type SetupStatus struct {
	Required bool `json:"required"`
}

// UserJSON is the public shape of a user.
type UserJSON struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	IsAdmin  bool   `json:"isAdmin"`
}

type setupHandler struct{ deps Deps }

func (h *setupHandler) status(w http.ResponseWriter, r *http.Request) {
	exists, err := h.deps.Users.Any(r.Context())
	if err != nil {
		h.internal(w, "setup status", err)
		return
	}
	writeJSON(w, http.StatusOK, SetupStatus{Required: !exists})
}

func (h *setupHandler) create(w http.ResponseWriter, r *http.Request) {
	// Requiring JSON also blocks cross-site form posts: forms can't send this
	// content type, and a cross-origin fetch with it needs a CORS preflight.
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, errorBody("unsupported_media_type"))
		return
	}

	var in auth.SetupInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSetupBody))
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

	ctx := r.Context()
	exists, err := h.deps.Users.Any(ctx)
	if err != nil {
		h.internal(w, "setup: check users", err)
		return
	}
	if exists {
		writeJSON(w, http.StatusConflict, errorBody("already_set_up"))
		return
	}

	if fields := auth.ValidateSetup(in); len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation", "fields": fields})
		return
	}

	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		h.internal(w, "setup: hash password", err)
		return
	}
	user, err := h.deps.Users.CreateFirstAdmin(ctx, auth.NormalizeUsername(in.Username), hash)
	if errors.Is(err, auth.ErrAlreadySetUp) {
		writeJSON(w, http.StatusConflict, errorBody("already_set_up"))
		return
	}
	if err != nil {
		h.internal(w, "setup: create admin", err)
		return
	}
	h.deps.Logger.Info("admin account created", "username", user.Username)

	token, sess, err := h.deps.Sessions.Create(ctx, user.ID)
	if err != nil {
		// The admin exists but has no session; the next visit goes to /login.
		h.internal(w, "setup: create session", err)
		return
	}
	auth.SetSessionCookie(w, r, token, sess.ExpiresAt, h.deps.CookieSecure)
	writeJSON(w, http.StatusCreated, map[string]UserJSON{"user": userJSON(user)})
}

func (h *setupHandler) internal(w http.ResponseWriter, msg string, err error) {
	h.deps.Logger.Error(msg, "err", err)
	writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
}

func errorBody(code string) map[string]string { return map[string]string{"error": code} }
