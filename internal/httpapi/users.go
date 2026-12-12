package httpapi

import (
	"errors"
	"net/http"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/ids"
)

const maxCreateUserBody = 4 << 10 // 4 KiB

// UserRowJSON is a user as the admin's Users page shows it.
type UserRowJSON struct {
	ID                 string `json:"id"` // UUIDv7
	Username           string `json:"username"`
	IsAdmin            bool   `json:"isAdmin"`
	MustChangePassword bool   `json:"mustChangePassword"`
	CreatedAt          string `json:"createdAt"` // RFC 3339, UTC, milliseconds
}

type usersHandler struct{ deps Deps }

// list answers GET /api/users (admin only) with every account, oldest first.
func (h *usersHandler) list(w http.ResponseWriter, r *http.Request) {
	users, err := h.deps.Users.List(r.Context())
	if err != nil {
		h.internal(w, "list users", err)
		return
	}
	rows := make([]UserRowJSON, 0, len(users))
	for _, u := range users {
		rows = append(rows, userRowJSON(u))
	}
	writeJSON(w, http.StatusOK, map[string][]UserRowJSON{"users": rows})
}

// create answers POST /api/users (admin only). The new account is never an
// admin and must change its initial password at first sign-in.
func (h *usersHandler) create(w http.ResponseWriter, r *http.Request) {
	var in auth.CreateUserInput
	if !decodeJSON(w, r, maxCreateUserBody, &in) {
		return
	}
	if fields := auth.ValidateCreateUser(in); len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation", "fields": fields})
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		h.internal(w, "create user: hash password", err)
		return
	}
	user, err := h.deps.Users.Create(r.Context(), auth.NormalizeUsername(in.Username), hash)
	if errors.Is(err, auth.ErrUsernameTaken) {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":  "username_taken",
			"fields": auth.FieldErrors{"username": auth.MsgUsernameTaken},
		})
		return
	}
	if err != nil {
		h.internal(w, "create user", err)
		return
	}
	admin, _ := auth.UserFrom(r.Context())
	h.deps.Logger.Info("user created", "username", user.Username, "by", admin.Username)
	writeJSON(w, http.StatusCreated, map[string]UserRowJSON{"user": userRowJSON(user)})
}

// delete answers DELETE /api/users/{id} (admin only). It removes the account
// and, through ON DELETE CASCADE, every session it has, so the user is
// locked out from their next request. The admin can't delete themselves.
func (h *usersHandler) delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ids.Valid(id) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	admin, _ := auth.UserFrom(r.Context())
	if id == admin.ID {
		writeJSON(w, http.StatusConflict, errorBody("cannot_delete_self"))
		return
	}
	name, err := h.deps.Users.Delete(r.Context(), id)
	if errors.Is(err, auth.ErrNoUser) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	if err != nil {
		h.internal(w, "delete user", err)
		return
	}
	h.deps.Logger.Info("user deleted", "username", name, "by", admin.Username)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *usersHandler) internal(w http.ResponseWriter, msg string, err error) {
	h.deps.Logger.Error(msg, "err", err)
	writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
}

func userRowJSON(u auth.User) UserRowJSON {
	return UserRowJSON{
		ID: u.ID, Username: u.Username, IsAdmin: u.IsAdmin, MustChangePassword: u.MustChangePassword,
		CreatedAt: u.CreatedAt.UTC().Format("2006-01-02T15:04:05.000Z07:00"),
	}
}
