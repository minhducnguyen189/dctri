package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/selfid"
)

// containerIDPattern is a full container ID, the form GET /api/containers returns.
var containerIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// RuntimeErrorBody is the 422 body for a failure the engine reported (AC 4).
type RuntimeErrorBody struct {
	Error   string `json:"error"`   // "runtime_error"
	Message string `json:"message"` // the engine's own text
}

type containerActionsHandler struct {
	deps Deps
}

type containerAction struct {
	name string // activity action
	run  func(engine.Runtime, context.Context, string) (engine.ContainerRef, error)
}

var (
	startAction   = containerAction{activity.ContainerStart, engine.Runtime.StartContainer}
	stopAction    = containerAction{activity.ContainerStop, engine.Runtime.StopContainer}
	restartAction = containerAction{activity.ContainerRestart, engine.Runtime.RestartContainer}
	removeAction  = containerAction{activity.ContainerRemove, engine.Runtime.RemoveContainer}
)

// handle answers POST /api/containers/{id}/start|stop|restart and
// DELETE /api/containers/{id} for any signed-in user: 204 when done, 404
// container_not_found, 409 self_container, upgrade_in_progress or
// container_running, 422 runtime_error with the engine's message, 503 runtime_unavailable, 500
// internal. Every request with a well-formed id is recorded in the
// activity log, whatever its result (AC 6).
func (h *containerActionsHandler) handle(a containerAction) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !containerIDPattern.MatchString(id) {
			writeJSON(w, http.StatusNotFound, errorBody("container_not_found"))
			return
		}
		entry := activity.Entry{Action: a.name, TargetID: id, Result: activity.ResultError}
		if u, ok := auth.UserFrom(r.Context()); ok {
			entry.UserID, entry.Username = u.ID, u.Username
		}
		// The action may outlive a client that gave up; its record must not.
		defer func() { h.record(context.WithoutCancel(r.Context()), entry) }()

		if selfid.Matches(h.deps.SelfContainerID, id) {
			entry.Message = "refused: dctri container"
			writeJSON(w, http.StatusConflict, errorBody("self_container"))
			return
		}
		if busy, err := h.upgrading(r.Context(), id); err != nil {
			entry.Message = "internal error"
			h.deps.Logger.Error("container action failed", "err", err)
			writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
			return
		} else if busy {
			entry.Message = "refused: upgrade in progress"
			writeJSON(w, http.StatusConflict, errorBody("upgrade_in_progress"))
			return
		}
		ref, err := a.run(h.deps.Engine, r.Context(), id)
		entry.TargetName = ref.Name
		var actionErr *engine.ActionError
		switch {
		case err == nil:
			entry.Result = activity.ResultOK
			h.deps.Logger.Info("container action", "action", a.name, "container", ref.Name, "by", entry.Username)
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, engine.ErrContainerNotFound):
			entry.Message = "not found"
			writeJSON(w, http.StatusNotFound, errorBody("container_not_found"))
		case errors.Is(err, engine.ErrContainerRunning):
			entry.Message = "refused: container is running"
			writeJSON(w, http.StatusConflict, errorBody("container_running"))
		case errors.As(err, &actionErr):
			entry.Message = actionErr.Message
			writeJSON(w, http.StatusUnprocessableEntity, RuntimeErrorBody{Error: "runtime_error", Message: actionErr.Message})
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
}

// upgrading reports whether the container is part of a running upgrade (story 021).
func (h *containerActionsHandler) upgrading(ctx context.Context, id string) (bool, error) {
	if h.deps.Upgrades == nil {
		return false, nil
	}
	return h.deps.Upgrades.Busy(ctx, id)
}

func (h *containerActionsHandler) record(ctx context.Context, e activity.Entry) {
	if h.deps.Activity == nil {
		return
	}
	if err := h.deps.Activity.Record(ctx, e); err != nil {
		h.deps.Logger.Error("activity not recorded", "err", err, "action", e.Action,
			"container", e.TargetName, "container_id", e.TargetID, "user", e.Username, "result", e.Result, "message", e.Message)
	}
}
