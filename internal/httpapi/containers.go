package httpapi

import (
	"net/http"
	"time"

	"github.com/minhducnguyen189/dctri/internal/selfid"
)

type containerJSON struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Image          string     `json:"image"`          // display reference, e.g. "nginx:1.25.3"
	ImageID        string     `json:"imageId"`        // "sha256:…"
	ImageExists    bool       `json:"imageExists"`    // the image is on the host: link to its page
	State          string     `json:"state"`          // created|running|paused|restarting|removing|exited|dead
	Status         string     `json:"status"`         // engine text, e.g. "Up 3 days"
	Ports          []string   `json:"ports"`          // published ports, e.g. "0.0.0.0:80→80"; always an array
	ComposeProject string     `json:"composeProject"` // "" when not part of a compose project
	Created        *time.Time `json:"created"`        // RFC 3339; null when unknown
	Self           bool       `json:"self"`           // dctri's own container: no actions (story 019)
}

// ContainersBody is the GET /api/containers 200 body.
type ContainersBody struct {
	Containers []containerJSON `json:"containers"` // always an array
}

type containersHandler struct {
	deps Deps
}

// list returns every container on the host, running or not, or 503
// runtime_unavailable. The client owns filtering and display order.
func (h *containersHandler) list(w http.ResponseWriter, r *http.Request) {
	ctrs, err := h.deps.Engine.ListContainers(r.Context())
	if err != nil {
		runtimeErr(w, h.deps.Logger, err)
		return
	}
	body := ContainersBody{Containers: make([]containerJSON, 0, len(ctrs))}
	for _, c := range ctrs {
		j := containerJSON{
			ID: c.ID, Name: c.Name, Image: c.Image, ImageID: c.ImageID, ImageExists: c.ImageExists,
			State: c.State, Status: c.Status, Ports: c.Ports, ComposeProject: c.ComposeProject,
			Created: timePtr(c.Created), Self: selfid.Matches(h.deps.SelfContainerID, c.ID),
		}
		if j.Ports == nil {
			j.Ports = []string{}
		}
		body.Containers = append(body.Containers, j)
	}
	writeJSON(w, http.StatusOK, body)
}

// timePtr is nil for the zero time, so JSON says null rather than year 1.
func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}
