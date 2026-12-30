package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/selfupdate"
)

// SelfUpdates is selfupdate.Service in production.
type SelfUpdates interface {
	Status(ctx context.Context) selfupdate.Info
	// Check looks for a newer release now. It returns ErrNotRelease, or why
	// the registry couldn't be read.
	Check(ctx context.Context) error
	// Start returns ErrNoUpdate, ErrRunning, *CannotError or *BusyError.
	Start(ctx context.Context, userID, username string) error
}

type selfUpdateHandler struct{ deps Deps }

// SelfUpdateJSON is dctri's version and what is known about a newer one.
type SelfUpdateJSON struct {
	Current           string             `json:"current"`
	CurrentReleaseURL string             `json:"currentReleaseUrl"` // "" when this build isn't a release
	CheckedAt         *time.Time         `json:"checkedAt"`         // the last successful check, UTC
	Latest            *string            `json:"latest"`
	ReleaseURL        string             `json:"releaseUrl"`
	CanUpdate         bool               `json:"canUpdate"` // false for everyone but the admin
	Reason            string             `json:"reason"`    // why not, for the admin
	Update            *SelfUpdateRunJSON `json:"update"`
}

// SelfUpdateRunJSON is the running or last update.
type SelfUpdateRunJSON struct {
	ID       string `json:"id"`
	To       string `json:"to"`
	Status   string `json:"status"`
	Step     string `json:"step"`
	Progress struct {
		Current int64 `json:"current"`
		Total   int64 `json:"total"`
	} `json:"progress"`
	Error         string `json:"error"` // this and the next two: admin only
	RollbackError string `json:"rollbackError"`
	LogTail       string `json:"logTail"`
}

func (h *selfUpdateHandler) get(w http.ResponseWriter, r *http.Request) {
	h.write(w, r, http.StatusOK)
}

func (h *selfUpdateHandler) write(w http.ResponseWriter, r *http.Request, status int) {
	u, _ := auth.UserFrom(r.Context())
	info := h.deps.SelfUpdates.Status(r.Context())
	out := SelfUpdateJSON{Current: info.Current, CurrentReleaseURL: selfupdate.ReleaseURL(info.Current)}
	if !info.CheckedAt.IsZero() {
		at := info.CheckedAt.UTC()
		out.CheckedAt = &at
	}
	if info.Latest != "" {
		out.Latest, out.ReleaseURL = &info.Latest, selfupdate.ReleaseURL(info.Latest)
		if u.IsAdmin {
			out.CanUpdate, out.Reason = info.Reason == "", info.Reason
		}
	}
	if st := info.Update; st != nil {
		run := &SelfUpdateRunJSON{ID: st.ID, To: st.To, Status: string(st.Status), Step: string(st.Step)}
		run.Progress.Current, run.Progress.Total = info.Progress.Current, info.Progress.Total
		if u.IsAdmin {
			run.Error, run.RollbackError, run.LogTail = st.Error, st.RollbackError, st.LogTail
		}
		out.Update = run
	}
	writeJSON(w, status, out)
}

// check handles POST /api/update/check.
func (h *selfUpdateHandler) check(w http.ResponseWriter, r *http.Request) {
	switch err := h.deps.SelfUpdates.Check(r.Context()); {
	case err == nil:
		h.write(w, r, http.StatusOK)
	case errors.Is(err, selfupdate.ErrNotRelease):
		writeJSON(w, http.StatusConflict, errorBody("not_a_release"))
	default:
		h.deps.Logger.Warn("could not check for a new dctri version", "err", err)
		writeJSON(w, http.StatusBadGateway, errorBody("check_failed"))
	}
}

func (h *selfUpdateHandler) start(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	err := h.deps.SelfUpdates.Start(r.Context(), u.ID, u.Username)
	var cannot *selfupdate.CannotError
	var busy *selfupdate.BusyError
	switch {
	case err == nil:
		h.write(w, r, http.StatusAccepted)
	case errors.Is(err, selfupdate.ErrNoUpdate):
		writeJSON(w, http.StatusConflict, errorBody("no_update"))
	case errors.Is(err, selfupdate.ErrRunning):
		writeJSON(w, http.StatusConflict, errorBody("update_running"))
	case errors.As(err, &cannot):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "cannot_update", "reason": cannot.Reason})
	case errors.As(err, &busy):
		writeJSON(w, http.StatusConflict, errorBody(busy.What+"_running"))
	default:
		h.deps.Logger.Error("start update", "by", u.Username, "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
	}
}

// WriteUpdating is the answer to every API request while dctri is about to be
// replaced by a newer version.
func WriteUpdating(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "5")
	writeJSON(w, http.StatusServiceUnavailable, errorBody("updating"))
}
