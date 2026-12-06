package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/minhducnguyen189/dctri/internal/auth"
)

// UserStore is the user persistence the handlers need. *auth.UserStore implements it.
type UserStore interface {
	Any(ctx context.Context) (bool, error)
	CreateFirstAdmin(ctx context.Context, username, passwordHash string) (auth.User, error)
	// ByUsername returns auth.ErrNoUser when no account has this username.
	ByUsername(ctx context.Context, username string) (u auth.User, passwordHash string, err error)
	// List returns every account, oldest first.
	List(ctx context.Context) ([]auth.User, error)
	// Create adds a non-admin account flagged to change its password;
	// auth.ErrUsernameTaken when the name exists (ignoring case).
	Create(ctx context.Context, username, passwordHash string) (auth.User, error)
	// PasswordHash returns auth.ErrNoUser for an unknown id.
	PasswordHash(ctx context.Context, userID string) (string, error)
	// ChangePassword stores the hash, clears the must-change flag and ends
	// every session of the user except keepTokenHash, in one transaction.
	// It returns how many sessions it ended.
	ChangePassword(ctx context.Context, userID, newHash string, keepTokenHash []byte) (int64, error)
	// Delete removes a non-admin account and its sessions, returning the
	// username; auth.ErrNoUser for an unknown id or the admin.
	Delete(ctx context.Context, id string) (string, error)
}

// SessionStore is the session persistence the handlers need. *auth.SessionStore implements it.
type SessionStore interface {
	Create(ctx context.Context, userID string) (token string, s auth.Session, err error)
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
	ID       string `json:"id"` // UUIDv7
	Username string `json:"username"`
	IsAdmin  bool   `json:"isAdmin"`
	// MustChangePassword: the user has to choose their own password before
	// anything but session, logout and POST /api/me/password works.
	MustChangePassword bool `json:"mustChangePassword"`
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
	var in auth.SetupInput
	if !decodeJSON(w, r, maxSetupBody, &in) {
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
