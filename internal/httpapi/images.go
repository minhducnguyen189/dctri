package httpapi

import (
	"net/http"
	"time"
)

type imageTagJSON struct {
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
}

type imageJSON struct {
	ID         string         `json:"id"`         // full "sha256:…"
	Tags       []imageTagJSON `json:"tags"`       // always an array; [] when untagged
	Size       int64          `json:"size"`       // bytes
	Created    *time.Time     `json:"created"`    // RFC 3339; null when unknown
	Containers int            `json:"containers"` // containers in any state using the image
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
		j := imageJSON{ID: img.ID, Tags: make([]imageTagJSON, 0, len(img.Tags)), Size: img.Size, Containers: img.Containers}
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
