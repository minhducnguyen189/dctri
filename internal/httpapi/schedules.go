package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/ids"
	"github.com/minhducnguyen189/dctri/internal/schedule"
)

// Schedules is the part of schedule.Service the schedule endpoints use.
type Schedules interface {
	Timezone() string
	List(ctx context.Context) ([]schedule.Schedule, error)
	Create(ctx context.Context, in schedule.Input) (schedule.Schedule, error)
	Update(ctx context.Context, id string, in schedule.Input) (schedule.Schedule, error)
	Delete(ctx context.Context, id string) (name string, err error)
}

// maxScheduleBody leaves room for the most repositories one schedule can have.
const maxScheduleBody = 64 << 10

type lastRunJSON struct {
	At        string            `json:"at"` // RFC 3339 with the server's offset
	Succeeded int               `json:"succeeded"`
	Failed    int               `json:"failed"`
	Pending   int               `json:"pending"` // scans still queued or running
	Error     schedule.RunError `json:"error"`   // "" unless scans could not be queued
}

type scheduleJSON struct {
	ID string `json:"id"`
	schedule.Input
	NextRun *string      `json:"nextRun"` // RFC 3339 with the server's offset; null when disabled
	LastRun *lastRunJSON `json:"lastRun"` // null until it has run
}

// SchedulesListBody is the GET /api/schedules 200 body.
type SchedulesListBody struct {
	Timezone  string         `json:"timezone"` // "Europe/Berlin"
	Schedules []scheduleJSON `json:"schedules"`
}

type schedulesHandler struct{ deps Deps }

// list answers GET /api/schedules (admin only). It reads only the database,
// so it works while the runtime is down.
func (h *schedulesHandler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.deps.Schedules.List(r.Context())
	if err != nil {
		h.internal(w, "list schedules", err)
		return
	}
	body := SchedulesListBody{Timezone: h.deps.Schedules.Timezone(), Schedules: make([]scheduleJSON, 0, len(list))}
	for _, s := range list {
		body.Schedules = append(body.Schedules, toScheduleJSON(s))
	}
	writeJSON(w, http.StatusOK, body)
}

// create answers POST /api/schedules (admin only).
func (h *schedulesHandler) create(w http.ResponseWriter, r *http.Request) {
	in, ok := h.input(w, r)
	if !ok {
		return
	}
	s, err := h.deps.Schedules.Create(r.Context(), in)
	if err != nil {
		h.saveFailed(w, "create schedule", err)
		return
	}
	h.log(r, "schedule created", s.Name)
	writeJSON(w, http.StatusCreated, map[string]scheduleJSON{"schedule": toScheduleJSON(s)})
}

// update answers PUT /api/schedules/{id} (admin only). It replaces every
// setting; the list's Enabled toggle uses it too.
func (h *schedulesHandler) update(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ids.Valid(id) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	in, ok := h.input(w, r)
	if !ok {
		return
	}
	s, err := h.deps.Schedules.Update(r.Context(), id, in)
	if err != nil {
		h.saveFailed(w, "update schedule", err)
		return
	}
	h.log(r, "schedule updated", s.Name)
	writeJSON(w, http.StatusOK, map[string]scheduleJSON{"schedule": toScheduleJSON(s)})
}

// delete answers DELETE /api/schedules/{id} (admin only). The scans it
// triggered stay in history.
func (h *schedulesHandler) delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ids.Valid(id) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	name, err := h.deps.Schedules.Delete(r.Context(), id)
	if errors.Is(err, schedule.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	if err != nil {
		h.internal(w, "delete schedule", err)
		return
	}
	h.log(r, "schedule deleted", name)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// input decodes and validates the body. When ok is false the error response
// is already written.
func (h *schedulesHandler) input(w http.ResponseWriter, r *http.Request) (in schedule.Input, ok bool) {
	if !decodeJSON(w, r, maxScheduleBody, &in) {
		return in, false
	}
	in, fields := schedule.Validate(in)
	if len(fields) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation", "fields": fields})
		return in, false
	}
	return in, true
}

func (h *schedulesHandler) saveFailed(w http.ResponseWriter, msg string, err error) {
	switch {
	case errors.Is(err, schedule.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
	case errors.Is(err, schedule.ErrNameTaken):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "name_taken", "fields": schedule.FieldErrors{"name": schedule.MsgNameTaken},
		})
	default:
		h.internal(w, msg, err)
	}
}

func (h *schedulesHandler) log(r *http.Request, msg, name string) {
	admin, _ := auth.UserFrom(r.Context())
	h.deps.Logger.Info(msg, "schedule", name, "by", admin.Username)
}

func (h *schedulesHandler) internal(w http.ResponseWriter, msg string, err error) {
	h.deps.Logger.Error(msg, "err", err)
	writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
}

func toScheduleJSON(s schedule.Schedule) scheduleJSON {
	out := scheduleJSON{ID: s.ID, Input: s.Input}
	out.Repositories = nonNil(s.Repositories)
	if s.NextRun != nil {
		next := s.NextRun.Format(time.RFC3339)
		out.NextRun = &next
	}
	if l := s.LastRun; l != nil {
		out.LastRun = &lastRunJSON{
			At: l.At.Format(time.RFC3339), Succeeded: l.Succeeded, Failed: l.Failed, Pending: l.Pending, Error: l.Error,
		}
	}
	return out
}
