package httpapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/auth"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/ids"
	"github.com/minhducnguyen189/dctri/internal/selfid"
	"github.com/minhducnguyen189/dctri/internal/upgrade"
)

// Upgrades is upgrade.Service in production.
type Upgrades interface {
	Options(ctx context.Context, containerID string) (upgrade.Options, error)
	Start(ctx context.Context, r upgrade.Request) (upgrade.Upgrade, error)
	List(ctx context.Context) ([]upgrade.Upgrade, error)
	Get(ctx context.Context, id string) (upgrade.Upgrade, error)
	Busy(ctx context.Context, containerID string) (bool, error)
}

type blockedJSON struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

type severePairJSON struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
}

type upgradeOptionJSON struct {
	Ref                string          `json:"ref"`   // sent back to start the upgrade
	Label              string          `json:"label"` // as displayed
	ImageID            string          `json:"imageId"`
	Created            *time.Time      `json:"created"`
	Older              bool            `json:"older"`
	SameTag            bool            `json:"sameTag"`
	ReadyWithinSeconds int             `json:"readyWithinSeconds"`
	Fixes              *severePairJSON `json:"fixes"` // null: not both scanned
	Adds               *severePairJSON `json:"adds"`
}

// UpgradeOptionsBody is the GET /api/containers/{id}/upgrade-options 200 body.
type UpgradeOptionsBody struct {
	ContainerName  string              `json:"containerName"`
	CurrentRef     string              `json:"currentRef"`
	CurrentLabel   string              `json:"currentLabel"`
	Repository     string              `json:"repository"` // "" when unknown
	ImageID        string              `json:"imageId"`
	ImageExists    bool                `json:"imageExists"`
	ComposeProject string              `json:"composeProject"`
	InPod          bool                `json:"inPod"`
	PodName        string              `json:"podName"`
	Blocked        *blockedJSON        `json:"blocked"`
	Options        []upgradeOptionJSON `json:"options"` // always an array, newest build first
}

type upgradeJSON struct {
	ID               string         `json:"id"`
	ContainerName    string         `json:"containerName"`
	OldContainerID   string         `json:"oldContainerId"`
	NewContainerID   string         `json:"newContainerId"` // "" until created
	OldImage         string         `json:"oldImage"`
	NewImage         string         `json:"newImage"`
	Status           upgrade.Status `json:"status"`
	Step             upgrade.Step   `json:"step"`
	HasHealth        bool           `json:"hasHealth"`
	OldKept          bool           `json:"oldKept"`
	Error            string         `json:"error"`
	RollbackError    string         `json:"rollbackError"`
	HasLog           bool           `json:"hasLog"`
	NewContainerLeft bool           `json:"newContainerLeft"`
	ScanID           *string        `json:"scanId"`
	ScanError        string         `json:"scanError"`
	TriggeredBy      *string        `json:"triggeredBy"` // null once the user is deleted
	StartedAt        time.Time      `json:"startedAt"`
	FinishedAt       *time.Time     `json:"finishedAt"`
}

type upgradeDetailJSON struct {
	upgradeJSON
	LogTail string `json:"logTail"`
}

// UpgradesListBody is the GET /api/upgrades 200 body.
type UpgradesListBody struct {
	Upgrades []upgradeJSON `json:"upgrades"` // always an array
}

// upgradeBlockedBody is the 409 upgrade_blocked body.
type upgradeBlockedBody struct {
	Error string `json:"error"`
	blockedJSON
}

type upgradesHandler struct {
	deps Deps
}

// options handles GET /api/containers/{id}/upgrade-options.
func (h *upgradesHandler) options(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !containerIDPattern.MatchString(id) {
		writeJSON(w, http.StatusNotFound, errorBody("container_not_found"))
		return
	}
	if selfid.Matches(h.deps.SelfContainerID, id) {
		writeJSON(w, http.StatusConflict, errorBody("self_container"))
		return
	}
	o, err := h.deps.Upgrades.Options(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUpgradeOptions(o))
}

// upgradeRef is a loose check; PlanUpgrade compares the ref with the host's own.
var upgradeRef = regexp.MustCompile(`^[^\s@]{1,512}:[\w][\w.-]{0,127}$`)

// start handles POST /api/containers/{id}/upgrade {ref, imageId}. Refused
// starts are recorded in the activity log, as for the other container
// actions; the service records how a started one ends.
func (h *upgradesHandler) start(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !containerIDPattern.MatchString(id) {
		writeJSON(w, http.StatusNotFound, errorBody("container_not_found"))
		return
	}
	var in struct {
		Ref     string `json:"ref"`
		ImageID string `json:"imageId"`
	}
	if !decodeJSON(w, r, 4<<10, &in) {
		return
	}
	field := ""
	switch {
	case !upgradeRef.MatchString(in.Ref):
		field = "ref"
	case !scanImageIDPattern.MatchString(in.ImageID):
		field = "imageId"
	}
	if field != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "field": field})
		return
	}
	user, _ := auth.UserFrom(r.Context())
	entry := activity.Entry{
		UserID: user.ID, Username: user.Username, Action: activity.ContainerUpgrade, TargetID: id, Result: activity.ResultError,
	}
	refused := func(msg string) {
		entry.Message = msg
		(&containerActionsHandler{deps: h.deps}).record(context.WithoutCancel(r.Context()), entry)
	}
	if selfid.Matches(h.deps.SelfContainerID, id) {
		refused("refused: dctri container")
		writeJSON(w, http.StatusConflict, errorBody("self_container"))
		return
	}
	u, err := h.deps.Upgrades.Start(r.Context(), upgrade.Request{
		ContainerID: id, Ref: in.Ref, ImageID: in.ImageID, UserID: user.ID, Username: user.Username,
	})
	if err != nil {
		entry.TargetName = u.ContainerName
		refused(h.fail(w, err))
		return
	}
	writeJSON(w, http.StatusAccepted, toUpgradeJSON(u))
}

// fail answers an Options or Start error and returns it in words for the
// activity log.
func (h *upgradesHandler) fail(w http.ResponseWriter, err error) string {
	var blocked *engine.BlockedError
	var actionErr *engine.ActionError
	switch {
	case errors.Is(err, upgrade.ErrBusy):
		writeJSON(w, http.StatusConflict, errorBody("upgrade_in_progress"))
		return "refused: upgrade in progress"
	case errors.Is(err, engine.ErrContainerNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("container_not_found"))
		return "not found"
	case errors.Is(err, engine.ErrNotRunning):
		writeJSON(w, http.StatusConflict, errorBody("container_not_running"))
		return "refused: container is not running"
	case errors.Is(err, engine.ErrImageChanged):
		writeJSON(w, http.StatusConflict, errorBody("image_changed"))
		return "refused: the image changed"
	case errors.As(err, &blocked):
		writeJSON(w, http.StatusConflict, upgradeBlockedBody{Error: "upgrade_blocked", blockedJSON: blockedJSON(*blocked)})
		return "refused: " + blocked.Code
	case errors.As(err, &actionErr):
		writeJSON(w, http.StatusUnprocessableEntity, RuntimeErrorBody{Error: "runtime_error", Message: actionErr.Message})
		return actionErr.Message
	case errors.Is(err, engine.ErrUnavailable):
		runtimeErr(w, h.deps.Logger, err)
		return "runtime unavailable"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	}
	h.internal(w, err)
	return "internal error"
}

func (h *upgradesHandler) internal(w http.ResponseWriter, err error) {
	h.deps.Logger.Error("upgrade request failed", "err", err)
	writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
}

// list handles GET /api/upgrades.
func (h *upgradesHandler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.deps.Upgrades.List(r.Context())
	if err != nil {
		h.internal(w, err)
		return
	}
	body := UpgradesListBody{Upgrades: make([]upgradeJSON, 0, len(list))}
	for _, u := range list {
		body.Upgrades = append(body.Upgrades, toUpgradeJSON(u))
	}
	writeJSON(w, http.StatusOK, body)
}

// get handles GET /api/upgrades/{id}.
func (h *upgradesHandler) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ids.Valid(id) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	u, err := h.deps.Upgrades.Get(r.Context(), id)
	if errors.Is(err, upgrade.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	if err != nil {
		h.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, upgradeDetailJSON{upgradeJSON: toUpgradeJSON(u), LogTail: u.LogTail})
}

func toUpgradeOptions(o upgrade.Options) UpgradeOptionsBody {
	body := UpgradeOptionsBody{
		ContainerName: o.Container.Name, CurrentRef: o.ConfigRef, CurrentLabel: o.Label, Repository: o.Repository,
		ImageID: o.ImageID, ImageExists: o.ImageExists, ComposeProject: o.ComposeProject, InPod: o.InPod, PodName: o.PodName,
		Options: make([]upgradeOptionJSON, 0, len(o.Options)),
	}
	if o.Blocked != nil {
		b := blockedJSON(*o.Blocked)
		body.Blocked = &b
	}
	for i, opt := range o.Options {
		j := upgradeOptionJSON{
			Ref: opt.Ref, Label: opt.Label, ImageID: opt.ImageID, Created: timePtr(opt.Created), Older: opt.Older,
			SameTag: opt.SameTag, ReadyWithinSeconds: int(opt.ReadyWithin.Round(time.Second).Seconds()),
		}
		if s := o.Scans[i]; s != nil {
			j.Fixes = &severePairJSON{Critical: s.Fixes.Critical, High: s.Fixes.High}
			j.Adds = &severePairJSON{Critical: s.Adds.Critical, High: s.Adds.High}
		}
		body.Options = append(body.Options, j)
	}
	return body
}

func toUpgradeJSON(u upgrade.Upgrade) upgradeJSON {
	return upgradeJSON{
		ID: u.ID, ContainerName: u.ContainerName, OldContainerID: u.OldContainerID, NewContainerID: u.NewContainerID,
		OldImage: u.OldImageRef, NewImage: engine.ShortRef(u.NewImageRef), Status: u.Status, Step: u.Step,
		HasHealth: u.HasHealth, OldKept: u.OldKept, Error: u.Error, RollbackError: u.RollbackError, HasLog: u.HasLog,
		NewContainerLeft: u.NewContainerLeft, ScanID: u.ScanID, ScanError: u.ScanError, TriggeredBy: u.Username,
		StartedAt: u.StartedAt.UTC(), FinishedAt: utcPtr(u.FinishedAt),
	}
}
