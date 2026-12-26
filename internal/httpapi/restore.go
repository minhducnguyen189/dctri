package httpapi

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/backup"
)

// Restores replaces dctri's data with an uploaded backup (story 025).
type Restores interface {
	// Stage checks an uploaded archive and keeps it for Apply. It returns
	// backup.ErrNotABackup, ErrCorrupted, ErrDiskFull or a *backup.NewerError.
	Stage(ctx context.Context, body io.Reader) (*backup.Staged, error)
	// Apply swaps the staged backup in and returns once dctri runs on it. With
	// fresh it is refused as soon as an account exists (auth.ErrAlreadySetUp).
	// Other errors: backup.ErrNoStaged, ErrRestoring, ErrUpgradeRunning and
	// ErrNotRestored. After any of them dctri runs on the previous data.
	Apply(ctx context.Context, id string, fresh bool) (*backup.Staged, error)
}

// uploadTimeout ends an upload that hangs.
const uploadTimeout = 30 * time.Minute

type restoreHandler struct{ deps Deps }

// StagedJSON describes an uploaded backup that waits for its confirmation.
type StagedJSON struct {
	ID         string `json:"id"`
	AppVersion string `json:"appVersion"`
	CreatedAt  string `json:"createdAt"`
}

// freshOnly lets a request through only while no account exists. Until then
// anyone can become the admin, so restoring needs no more than that.
func (h *restoreHandler) freshOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		exists, err := h.deps.Users.Any(r.Context())
		if err != nil {
			h.internal(w, "restore: check users", err)
			return
		}
		if exists {
			writeJSON(w, http.StatusConflict, errorBody("already_set_up"))
			return
		}
		next(w, r)
	}
}

// upload takes the archive as the request body, not as a form. The current
// data isn't touched.
func (h *restoreHandler) upload(w http.ResponseWriter, r *http.Request) {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/gzip" {
		writeJSON(w, http.StatusUnsupportedMediaType, errorBody("unsupported_media_type"))
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(uploadTimeout)) // unsupported in tests

	s, err := h.deps.Restores.Stage(r.Context(), r.Body)
	if err == nil {
		writeJSON(w, http.StatusOK, StagedJSON{ID: s.ID, AppVersion: s.Manifest.AppVersion, CreatedAt: s.Manifest.CreatedAt})
		return
	}
	// Answering while the browser still sends would reset the connection, and
	// it would report a network error instead of the reason.
	_, _ = io.Copy(io.Discard, r.Body)

	h.deps.Logger.Warn("uploaded backup refused", "err", err)
	var newer *backup.NewerError
	switch {
	case errors.As(err, &newer):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{
			"error": "newer_version", "appVersion": newer.AppVersion, "currentVersion": h.deps.Version,
		})
	case errors.Is(err, backup.ErrNotABackup):
		writeJSON(w, http.StatusUnprocessableEntity, errorBody("not_a_backup"))
	case errors.Is(err, backup.ErrCorrupted):
		writeJSON(w, http.StatusUnprocessableEntity, errorBody("corrupted"))
	case errors.Is(err, backup.ErrDiskFull):
		writeJSON(w, http.StatusInsufficientStorage, errorBody("disk_full"))
	default:
		writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
	}
}

// apply replaces all data with the staged backup and ends the caller's session
// with everyone else's.
func (h *restoreHandler) apply(fresh bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		by := "setup"
		if u, ok := auth.UserFrom(r.Context()); ok {
			by = u.Username
		}
		s, err := h.deps.Restores.Apply(r.Context(), r.PathValue("id"), fresh)
		switch {
		case err == nil:
			h.deps.Logger.Info("backup restored", "by", by, "app_version", s.Manifest.AppVersion,
				"schema_version", s.Manifest.SchemaVersion, "created_at", s.Manifest.CreatedAt)
			auth.ClearSessionCookie(w, r, h.deps.CookieSecure)
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, backup.ErrNoStaged):
			writeJSON(w, http.StatusNotFound, errorBody("restore_not_found"))
		case errors.Is(err, backup.ErrRestoring):
			WriteRestoring(w)
		case errors.Is(err, backup.ErrUpgradeRunning):
			writeJSON(w, http.StatusConflict, errorBody("upgrade_running"))
		case errors.Is(err, auth.ErrAlreadySetUp):
			writeJSON(w, http.StatusConflict, errorBody("already_set_up"))
		default:
			h.deps.Logger.Error("restore backup", "by", by, "err", err)
			writeJSON(w, http.StatusInternalServerError, errorBody("restore_failed"))
		}
	}
}

func (h *restoreHandler) internal(w http.ResponseWriter, msg string, err error) {
	h.deps.Logger.Error(msg, "err", err)
	writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
}

// WriteRestoring is the answer to every API request while a restore replaces
// the data.
func WriteRestoring(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "5")
	writeJSON(w, http.StatusServiceUnavailable, errorBody("restoring"))
}
