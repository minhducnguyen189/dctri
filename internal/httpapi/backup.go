package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/backup"
)

// Backups is the part of backup.Service the backup endpoint uses.
type Backups interface {
	Create(ctx context.Context) (*backup.Backup, error)
}

type backupHandler struct{ deps Deps }

// download answers POST /api/backup (admin only) with a .tar.gz of dctri's
// data. It is a POST so that the same-origin check covers it. The snapshot is
// complete before the first byte is sent, so its failures are JSON errors.
func (h *backupHandler) download(w http.ResponseWriter, r *http.Request) {
	b, err := h.deps.Backups.Create(r.Context())
	if errors.Is(err, backup.ErrDiskFull) {
		h.deps.Logger.Error("create backup", "err", err)
		writeJSON(w, http.StatusInsufficientStorage, errorBody("disk_full"))
		return
	}
	if err != nil {
		h.deps.Logger.Error("create backup", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
		return
	}
	defer func() {
		if err := b.Close(); err != nil {
			h.deps.Logger.Warn("remove backup snapshot", "err", err)
		}
	}()

	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+b.Filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if err := b.Write(w); err != nil {
		h.deps.Logger.Error("send backup", "err", err)
		// Cut the connection: returning would end the response normally and
		// pass off a truncated file as complete.
		panic(http.ErrAbortHandler)
	}
	user, _ := auth.UserFrom(r.Context())
	h.deps.Logger.Info("backup downloaded", "username", user.Username, "file", b.Filename, "schema_version", b.Manifest.SchemaVersion)
}
