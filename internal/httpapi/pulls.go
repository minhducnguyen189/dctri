package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/ids"
	"github.com/minhducnguyen189/dctri/internal/pull"
)

// Pulls is pull.Service in production (story 020).
type Pulls interface {
	Start(ctx context.Context, r pull.Request) (pull.Job, bool, error)
	Get(id string) (pull.Job, error)
	List(repository string) []pull.Job
	ActiveRefs() []string
}

type pullErrorJSON struct {
	Code    string `json:"code"`    // engine.PullCode or runtime_unavailable
	Message string `json:"message"` // the engine's own words
}

type pullJSON struct {
	ID         string           `json:"id"`
	Ref        string           `json:"ref"`
	Repository string           `json:"repository"`
	Tag        string           `json:"tag"`
	Registry   string           `json:"registry"` // "Docker Hub"; the host for other registries
	Status     pull.Status      `json:"status"`   // running, succeeded, up_to_date, failed
	Progress   pullProgressJSON `json:"progress"`
	ScanAfter  bool             `json:"scanAfter"`
	ImageID    *string          `json:"imageId"`
	Size       int64            `json:"size"`
	ScanID     *string          `json:"scanId"`
	ScanError  string           `json:"scanError"`
	Error      *pullErrorJSON   `json:"error"`
	StartedAt  time.Time        `json:"startedAt"`
	FinishedAt *time.Time       `json:"finishedAt"`
}

type createdPullJSON struct {
	pullJSON
	Created bool `json:"created"`
}

// PullsListBody is GET /api/pulls?repository=….
type PullsListBody struct {
	Pulls []pullJSON `json:"pulls"`
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func toPullJSON(j pull.Job) pullJSON {
	out := pullJSON{
		ID: j.ID, Ref: j.Ref, Repository: j.Repository, Tag: j.Tag, Registry: registryLabel(j.Ref), Status: j.Status,
		Progress: pullProgressJSON{Current: j.Progress.Current, Total: j.Progress.Total,
			Layers: j.Progress.Layers, LayersDone: j.Progress.LayersDone},
		ScanAfter: j.ScanAfter, ImageID: strPtr(j.ImageID), Size: j.Size, ScanID: strPtr(j.ScanID),
		ScanError: j.ScanError, StartedAt: j.StartedAt.UTC(), FinishedAt: utcPtr(j.FinishedAt),
	}
	if j.Status == pull.StatusFailed {
		out.Error = &pullErrorJSON{Code: j.ErrorCode, Message: j.Error}
	}
	return out
}

type pullsHandler struct {
	deps Deps
}

// create handles POST /api/pulls {ref, scanAfter}.
func (h *pullsHandler) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Ref       string `json:"ref"`
		ScanAfter bool   `json:"scanAfter"`
	}
	if !decodeJSON(w, r, 4<<10, &in) {
		return
	}
	user, _ := auth.UserFrom(r.Context())
	j, created, err := h.deps.Pulls.Start(r.Context(), pull.Request{
		Ref: in.Ref, ScanAfter: in.ScanAfter, UserID: user.ID, Username: user.Username,
	})
	var bad *pull.BadRequestError
	switch {
	case errors.As(err, &bad):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "field": bad.Field})
		return
	case err != nil:
		h.deps.Logger.Error("pull request failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
		return
	}
	status := http.StatusAccepted
	if !created {
		status = http.StatusOK
	}
	writeJSON(w, status, createdPullJSON{pullJSON: toPullJSON(j), Created: created})
}

// get handles GET /api/pulls/{id}.
func (h *pullsHandler) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ids.Valid(id) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	j, err := h.deps.Pulls.Get(id)
	if errors.Is(err, pull.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	if err != nil {
		h.deps.Logger.Error("pull request failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
		return
	}
	writeJSON(w, http.StatusOK, toPullJSON(j))
}

// list handles GET /api/pulls?repository=nginx: the newest pull per tag.
func (h *pullsHandler) list(w http.ResponseWriter, r *http.Request) {
	repo := r.URL.Query().Get("repository")
	if !pull.ValidRepository(repo) {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_repository"))
		return
	}
	jobs := h.deps.Pulls.List(repo)
	body := PullsListBody{Pulls: make([]pullJSON, 0, len(jobs))}
	for _, j := range jobs {
		body.Pulls = append(body.Pulls, toPullJSON(j))
	}
	writeJSON(w, http.StatusOK, body)
}
