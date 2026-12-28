package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

type imageTagJSON struct {
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
}

type imageJSON struct {
	ID         string         `json:"id"`               // full "sha256:…"
	Tags       []imageTagJSON `json:"tags"`             // always an array; [] when untagged
	Size       int64          `json:"size"`             // bytes
	Created    *time.Time     `json:"created"`          // RFC 3339; null when unknown
	Containers int            `json:"containers"`       // containers in any state using the image
	Digest     string         `json:"digest,omitempty"` // "repo@sha256:…" of an untagged image pulled by digest
}

// ImagesBody is the GET /api/images 200 body.
type ImagesBody struct {
	Images []imageJSON `json:"images"` // always an array
}

type imagesHandler struct {
	deps Deps
}

// list returns the top-level images on the host, one entry per image ID with
// all its tags, or 503 runtime_unavailable. The client owns display order.
func (h *imagesHandler) list(w http.ResponseWriter, r *http.Request) {
	imgs, err := h.deps.Engine.ListImages(r.Context())
	if err != nil {
		runtimeErr(w, h.deps.Logger, err)
		return
	}
	body := ImagesBody{Images: make([]imageJSON, 0, len(imgs))}
	for _, img := range imgs {
		j := imageJSON{ID: img.ID, Tags: make([]imageTagJSON, 0, len(img.Tags)), Size: img.Size, Containers: img.Containers, Digest: img.Digest}
		for _, t := range img.Tags {
			j.Tags = append(j.Tags, imageTagJSON{Repository: t.Repository, Tag: t.Tag})
		}
		if !img.Created.IsZero() {
			c := img.Created.UTC()
			j.Created = &c
		}
		body.Images = append(body.Images, j)
	}
	writeJSON(w, http.StatusOK, body)
}

type containerRefJSON struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
}

type imageDetailJSON struct {
	ID         string             `json:"id"`         // full "sha256:…"
	Tags       []imageTagJSON     `json:"tags"`       // always an array; [] when untagged
	Size       int64              `json:"size"`       // bytes
	Created    *time.Time         `json:"created"`    // RFC 3339; null when unknown
	Containers []containerRefJSON `json:"containers"` // containers in any state using the image; always an array
}

// ImageDetailBody is the GET /api/images/{id} 200 body.
type ImageDetailBody struct {
	Image imageDetailJSON `json:"image"`
}

// imageIDPattern is the {id} path segment: the 64 hex characters of the
// content ID, without "sha256:".
var imageIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// detail returns one image and the containers using it: 400 invalid_id for a
// malformed id, 404 not_found when the engine has no such image, 503
// runtime_unavailable when the engine can't be reached.
func (h *imagesHandler) detail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !imageIDPattern.MatchString(id) {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_id"))
		return
	}
	img, err := h.deps.Engine.ImageDetail(r.Context(), id)
	if errors.Is(err, engine.ErrImageNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody("not_found"))
		return
	}
	if err != nil {
		runtimeErr(w, h.deps.Logger, err)
		return
	}
	j := imageDetailJSON{
		ID: img.ID, Tags: make([]imageTagJSON, 0, len(img.Tags)), Size: img.Size,
		Created: timePtr(img.Created), Containers: make([]containerRefJSON, 0, len(img.Containers)),
	}
	for _, t := range img.Tags {
		j.Tags = append(j.Tags, imageTagJSON{Repository: t.Repository, Tag: t.Tag})
	}
	for _, c := range img.Containers {
		j.Containers = append(j.Containers, containerRefJSON{ID: c.ID, Name: c.Name, State: c.State})
	}
	writeJSON(w, http.StatusOK, ImageDetailBody{Image: j})
}
