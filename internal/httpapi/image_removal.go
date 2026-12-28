package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/upgrade"
)

type imageRemovalHandler struct {
	deps Deps
}

// PruneBody is the POST /api/images/prune 200 body.
type PruneBody struct {
	Removed   int   `json:"removed"`   // images deleted
	Reclaimed int64 `json:"reclaimed"` // bytes, as the engine reports them
}

// imageWork is the images dctri itself is working with: being scanned,
// pulled, evaluated or upgraded to.
type imageWork struct {
	ids  []string // "sha256:…"
	refs []string // "nginx:1.27.3"
}

func (w imageWork) any() bool { return len(w.ids)+len(w.refs) > 0 }

func (w imageWork) uses(id string, names []string) bool {
	return slices.Contains(w.ids, id) ||
		slices.ContainsFunc(names, func(n string) bool { return slices.Contains(w.refs, n) })
}

// remove answers DELETE /api/images/{id} for any signed-in user: 204 when
// done, 400 invalid_id, 404 not_found, 409 image_in_use (a container uses it)
// or image_busy (dctri is working with it), 422 runtime_error with the
// engine's message, 503 runtime_unavailable. Scan results are kept.
func (h *imageRemovalHandler) remove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !imageIDPattern.MatchString(id) {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_id"))
		return
	}
	entry := newEntry(r, activity.ImageRemove)
	entry.TargetID = "sha256:" + id
	defer func() { h.record(r, entry) }()

	img, err := h.deps.Engine.ImageDetail(r.Context(), id)
	if err != nil {
		h.fail(w, &entry, err)
		return
	}
	names := make([]string, 0, len(img.Tags))
	for _, t := range img.Tags {
		names = append(names, t.Repository+":"+t.Tag)
	}
	if len(names) > 0 {
		entry.TargetName = names[0]
	}
	work, err := h.work(r.Context())
	if err != nil {
		h.fail(w, &entry, err)
		return
	}
	if work.uses("sha256:"+id, names) {
		entry.Message = "refused: in use by dctri"
		writeJSON(w, http.StatusConflict, errorBody("image_busy"))
		return
	}
	if err := h.deps.Engine.RemoveImage(r.Context(), id); err != nil {
		h.fail(w, &entry, err)
		return
	}
	entry.Result = activity.ResultOK
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// prune answers POST /api/images/prune: the engine deletes every untagged
// image no container uses. The engine doesn't know what dctri is working
// with, so this is refused with 409 images_busy while there is any such work.
func (h *imageRemovalHandler) prune(w http.ResponseWriter, r *http.Request) {
	// The engine finishes a prune whether or not the browser waits for it.
	r = r.WithContext(context.WithoutCancel(r.Context()))
	entry := newEntry(r, activity.ImagePrune)
	defer func() { h.record(r, entry) }()

	work, err := h.work(r.Context())
	if err != nil {
		h.fail(w, &entry, err)
		return
	}
	if work.any() {
		entry.Message = "refused: dctri is working with images"
		writeJSON(w, http.StatusConflict, errorBody("images_busy"))
		return
	}
	res, err := h.deps.Engine.PruneImages(r.Context())
	if err != nil {
		h.fail(w, &entry, err)
		return
	}
	entry.Result, entry.Message = activity.ResultOK, fmt.Sprintf("%d deleted, %d bytes reclaimed", res.Removed, res.Reclaimed)
	writeJSON(w, http.StatusOK, PruneBody{Removed: res.Removed, Reclaimed: res.Reclaimed})
}

func (h *imageRemovalHandler) work(ctx context.Context) (imageWork, error) {
	var w imageWork
	if h.deps.Scans != nil {
		jobs, err := h.deps.Scans.Active(ctx)
		if err != nil {
			return w, err
		}
		for _, j := range jobs {
			w.ids = append(w.ids, j.ImageID)
		}
	}
	if h.deps.Pulls != nil {
		w.refs = append(w.refs, h.deps.Pulls.ActiveRefs()...)
	}
	if h.deps.Evaluations != nil {
		evals, err := h.deps.Evaluations.Active(ctx)
		if err != nil {
			return w, err
		}
		for _, e := range evals {
			w.ids = append(w.ids, e.ImageID)
			w.refs = append(w.refs, e.CandidateRef())
			if e.CandidateImageID != nil {
				w.ids = append(w.ids, *e.CandidateImageID)
			}
		}
	}
	if h.deps.Upgrades != nil {
		ups, err := h.deps.Upgrades.List(ctx)
		if err != nil {
			return w, err
		}
		for _, u := range ups {
			if u.Status == upgrade.StatusRunning {
				w.ids = append(w.ids, u.OldImageID, u.NewImageID)
			}
		}
	}
	return w, nil
}

// fail writes the answer for err and notes it in the activity entry.
func (h *imageRemovalHandler) fail(w http.ResponseWriter, entry *activity.Entry, err error) {
	var ae *engine.ActionError
	switch {
	case errors.Is(err, engine.ErrImageNotFound):
		entry.Message = "not found"
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
	case errors.Is(err, engine.ErrImageInUse):
		entry.Message = "refused: used by a container"
		writeJSON(w, http.StatusConflict, errorBody("image_in_use"))
	case errors.As(err, &ae):
		entry.Message = ae.Message
		writeJSON(w, http.StatusUnprocessableEntity, RuntimeErrorBody{Error: "runtime_error", Message: ae.Message})
	case errors.Is(err, engine.ErrUnavailable):
		entry.Message = "runtime unavailable"
		runtimeErr(w, h.deps.Logger, err)
	case errors.Is(err, context.Canceled):
		entry.Message = "cancelled"
	default:
		entry.Message = "internal error"
		runtimeErr(w, h.deps.Logger, err)
	}
}

func newEntry(r *http.Request, action string) activity.Entry {
	e := activity.Entry{Action: action, Result: activity.ResultError}
	if u, ok := auth.UserFrom(r.Context()); ok {
		e.UserID, e.Username = u.ID, u.Username
	}
	return e
}

func (h *imageRemovalHandler) record(r *http.Request, e activity.Entry) {
	if h.deps.Activity == nil {
		return
	}
	// The action may outlive a client that gave up; its record must not be lost.
	if err := h.deps.Activity.Record(context.WithoutCancel(r.Context()), e); err != nil {
		h.deps.Logger.Error("activity not recorded", "err", err, "action", e.Action,
			"image", e.TargetName, "image_id", e.TargetID, "user", e.Username, "result", e.Result, "message", e.Message)
	}
}
