package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/evaluate"
	"github.com/minhducnguyen189/dctri/internal/ids"
	"github.com/minhducnguyen189/dctri/internal/registry"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

// Evaluations is evaluate.Service in production (story 017).
type Evaluations interface {
	Start(ctx context.Context, r evaluate.Request) (evaluate.Evaluation, bool, error)
	Get(ctx context.Context, id string) (evaluate.View, error)
	List(ctx context.Context, imageID string) ([]evaluate.View, error)
	Active(ctx context.Context) ([]evaluate.Evaluation, error)
}

// evaluationRows is how many rows per group GET /api/evaluations/{id} returns.
const evaluationRows = 5

type pullProgressJSON struct {
	Current    int64 `json:"current"`
	Total      int64 `json:"total"` // 0 = unknown
	Layers     int   `json:"layers"`
	LayersDone int   `json:"layersDone"`
}

type evaluationErrorJSON struct {
	Code    string `json:"code"`    // engine.PullCode, scan_failed, interrupted, user_deleted, timed_out
	Message string `json:"message"` // the engine's or scan's own words
}

type evaluationGroupJSON struct {
	Counts countsJSON       `json:"counts"`
	Total  int              `json:"total"`
	Rows   []compareRowJSON `json:"rows"` // first evaluationRows; [] in the list
}

type dbDatesJSON struct {
	Current   *time.Time `json:"current"`
	Candidate *time.Time `json:"candidate"`
}

type evaluationJSON struct {
	ID                string               `json:"id"`
	ImageID           string               `json:"imageId"`
	Repository        string               `json:"repository"`
	Registry          string               `json:"registry"` // "Docker Hub"; the host for other registries
	CurrentTag        string               `json:"currentTag"`
	CandidateTag      string               `json:"candidateTag"`
	Status            evaluate.Status      `json:"status"`
	Step              *evaluate.Step       `json:"step"` // null while queued and once succeeded
	CurrentScanID     *string              `json:"currentScanId"`
	CurrentScanReused bool                 `json:"currentScanReused"`
	CurrentScanAt     *time.Time           `json:"currentScanFinishedAt"` // the reused scan's finish; null otherwise
	CandidateScanID   *string              `json:"candidateScanId"`
	FailedScanID      *string              `json:"failedScanId"`
	PulledSize        int64                `json:"pulledSize"`
	Downloaded        bool                 `json:"downloaded"`
	Progress          *pullProgressJSON    `json:"progress"`
	BlockedBy         string               `json:"blockedBy"`
	Error             *evaluationErrorJSON `json:"error"`
	TriggeredBy       *string              `json:"triggeredBy"`
	QueuedAt          time.Time            `json:"queuedAt"`
	FinishedAt        *time.Time           `json:"finishedAt"`
	DBUpdatedAt       *dbDatesJSON         `json:"dbUpdatedAt"` // only with a result
	WouldFix          *evaluationGroupJSON `json:"wouldFix"`
	WouldIntroduce    *evaluationGroupJSON `json:"wouldIntroduce"`
	StillPresent      *evaluationGroupJSON `json:"stillPresent"`
}

type createdEvaluationJSON struct {
	evaluationJSON
	Created bool `json:"created"`
}

// EvaluationsListBody is GET /api/evaluations?imageId=….
type EvaluationsListBody struct {
	Evaluations []evaluationJSON `json:"evaluations"`
}

type evaluationsHandler struct {
	deps Deps
}

// create handles POST /api/evaluations {imageId, ref, tag}.
func (h *evaluationsHandler) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ImageID string `json:"imageId"`
		Ref     string `json:"ref"`
		Tag     string `json:"tag"`
	}
	if !decodeJSON(w, r, 4<<10, &in) {
		return
	}
	user, _ := auth.UserFrom(r.Context())
	e, created, err := h.deps.Evaluations.Start(r.Context(), evaluate.Request{
		ImageID: in.ImageID, Ref: in.Ref, Tag: in.Tag, UserID: user.ID,
	})
	var bad *evaluate.BadRequestError
	switch {
	case errors.As(err, &bad):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "field": bad.Field})
		return
	case errors.Is(err, engine.ErrImageNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("image_not_found"))
		return
	case errors.Is(err, engine.ErrUnavailable):
		runtimeErr(w, h.deps.Logger, err)
		return
	case err != nil:
		h.internal(w, err)
		return
	}
	v, err := h.deps.Evaluations.Get(r.Context(), e.ID)
	if err != nil {
		h.internal(w, err)
		return
	}
	status := http.StatusAccepted
	if !created {
		status = http.StatusOK
	}
	writeJSON(w, status, createdEvaluationJSON{evaluationJSON: toEvaluationJSON(v, evaluationRows), Created: created})
}

// list handles GET /api/evaluations?imageId=sha256:….
func (h *evaluationsHandler) list(w http.ResponseWriter, r *http.Request) {
	imageID := r.URL.Query().Get("imageId")
	if !scanImageIDPattern.MatchString(imageID) {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_image_id"))
		return
	}
	views, err := h.deps.Evaluations.List(r.Context(), imageID)
	if err != nil {
		h.internal(w, err)
		return
	}
	body := EvaluationsListBody{Evaluations: make([]evaluationJSON, 0, len(views))}
	for _, v := range views {
		body.Evaluations = append(body.Evaluations, toEvaluationJSON(v, 0))
	}
	writeJSON(w, http.StatusOK, body)
}

// get handles GET /api/evaluations/{id}. With ?rows=all, for exports, each
// group has all its rows; with any other value the first evaluationRows.
func (h *evaluationsHandler) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ids.Valid(id) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	v, err := h.deps.Evaluations.Get(r.Context(), id)
	if errors.Is(err, evaluate.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	if err != nil {
		h.internal(w, err)
		return
	}
	rows := evaluationRows
	if r.URL.Query().Get("rows") == "all" {
		rows = math.MaxInt
	}
	writeJSON(w, http.StatusOK, toEvaluationJSON(v, rows))
}

func (h *evaluationsHandler) internal(w http.ResponseWriter, err error) {
	h.deps.Logger.Error("evaluation request failed", "err", err)
	writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
}

// registryLabel is story 016's label ("Docker Hub") or, for a registry dctri
// doesn't read tags from, its host.
func registryLabel(ref string) string {
	repo, _, err := registry.Resolve(ref)
	var unsupported *registry.UnsupportedError
	switch {
	case err == nil:
		return repo.Label
	case errors.As(err, &unsupported):
		return unsupported.Host
	}
	return ""
}

func toEvaluationJSON(v evaluate.View, rows int) evaluationJSON {
	j := evaluationJSON{
		ID: v.ID, ImageID: v.ImageID, Repository: v.Repository, Registry: registryLabel(v.CurrentRef()),
		CurrentTag: v.CurrentTag, CandidateTag: v.CandidateTag, Status: v.Status,
		CurrentScanID: v.CurrentScanID, CurrentScanReused: v.CurrentScanReused, CurrentScanAt: utcPtr(v.CurrentScanFinishedAt),
		CandidateScanID: v.CandidateScanID, FailedScanID: v.FailedScanID(),
		PulledSize: v.PulledSize, Downloaded: v.Downloaded, BlockedBy: v.BlockedBy,
		TriggeredBy: v.Username, QueuedAt: v.QueuedAt.UTC(), FinishedAt: utcPtr(v.FinishedAt),
	}
	if v.Step != evaluate.StepNone {
		step := v.Step
		j.Step = &step
	}
	if v.Progress != nil {
		j.Progress = &pullProgressJSON{Current: v.Progress.Current, Total: v.Progress.Total,
			Layers: v.Progress.Layers, LayersDone: v.Progress.LayersDone}
	}
	if v.Status == evaluate.StatusFailed {
		j.Error = &evaluationErrorJSON{Code: v.ErrorCode, Message: v.Error}
	}
	if res := v.Result; res != nil {
		j.DBUpdatedAt = &dbDatesJSON{Current: utcPtr(res.CurrentScan.DBUpdatedAt), Candidate: utcPtr(res.CandidateScan.DBUpdatedAt)}
		j.WouldFix = toEvaluationGroupJSON(res.Comparison.Fixed, rows)
		j.WouldIntroduce = toEvaluationGroupJSON(res.Comparison.New, rows)
		j.StillPresent = toEvaluationGroupJSON(res.Comparison.Still, rows)
	}
	return j
}

func toEvaluationGroupJSON(g scan.DiffGroup, rows int) *evaluationGroupJSON {
	full := toCompareGroupJSON(g)
	if len(full.Rows) > rows {
		full.Rows = full.Rows[:rows]
	}
	return &evaluationGroupJSON{Counts: full.Counts, Total: len(g.Rows), Rows: full.Rows}
}
