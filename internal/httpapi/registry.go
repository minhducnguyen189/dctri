package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/minhducnguyen189/dctri/internal/registry"
)

// RegistryTags lists and classifies an image reference's tags; *registry.Service
// in production.
type RegistryTags interface {
	Tags(ctx context.Context, ref string, refresh bool) (registry.Result, error)
}

// TagsBody is the GET /api/registry/tags 200 body.
type TagsBody struct {
	Ref        string   `json:"ref"`        // as requested
	Repository string   `json:"repository"` // "docker.io/library/nginx"
	Registry   string   `json:"registry"`   // "Docker Hub", "ghcr.io", "quay.io"
	Current    string   `json:"current"`    // the reference's tag
	Versioned  bool     `json:"versioned"`  // current parsed as a version
	FetchedAt  string   `json:"fetchedAt"`  // RFC 3339 UTC
	Cached     bool     `json:"cached"`
	Truncated  bool     `json:"truncated"`
	SameMinor  []string `json:"sameMinor"` // every list is an array, newest first
	SameMajor  []string `json:"sameMajor"`
	NewerMajor []string `json:"newerMajor"`
	Versions   []string `json:"versions"` // only when !versioned
	Other      []string `json:"other"`
}

// RegistryErrorBody is the 502/422 body of a registry failure.
type RegistryErrorBody struct {
	Error      string `json:"error"`      // "registry"
	Code       string `json:"code"`       // registry.Code, or "unsupported_registry"
	Registry   string `json:"registry"`   // label; "" for unsupported_registry
	Repository string `json:"repository"` // familiar short form; "" for unsupported_registry
	Host       string `json:"host"`       // only for unsupported_registry
	RetryAfter int    `json:"retryAfter"` // seconds, rounded up; 0 if unknown
}

type registryHandler struct {
	deps Deps
}

// tags handles GET /api/registry/tags?ref=<image ref>[&refresh=1] (story 016).
// It needs no container runtime: the client sends refs of the image's tags.
func (h *registryHandler) tags(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ref := q.Get("ref")
	res, err := h.deps.Registry.Tags(r.Context(), ref, q.Get("refresh") == "1")
	var unsupported *registry.UnsupportedError
	var rerr *registry.Error
	switch {
	case ref == "" || errors.Is(err, registry.ErrInvalidRef):
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_ref"))
	case errors.As(err, &unsupported):
		writeJSON(w, http.StatusUnprocessableEntity, RegistryErrorBody{
			Error: "registry", Code: "unsupported_registry", Host: unsupported.Host,
		})
	case errors.As(err, &rerr):
		h.deps.Logger.Warn("registry tags failed", "repository", res.Repo.Key(), "code", rerr.Code, "status", rerr.Status, "err", rerr.Err)
		writeJSON(w, http.StatusBadGateway, RegistryErrorBody{
			Error: "registry", Code: string(rerr.Code), Registry: res.Repo.Label, Repository: res.Repo.Short(),
			RetryAfter: int(math.Ceil(rerr.RetryAfter.Seconds())),
		})
	case err != nil:
		h.deps.Logger.Error("registry tags failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody("internal"))
	default:
		g := res.Groups
		writeJSON(w, http.StatusOK, TagsBody{
			Ref: ref, Repository: res.Repo.Key(), Registry: res.Repo.Label, Current: res.Current,
			Versioned: g.Versioned, FetchedAt: res.List.FetchedAt.UTC().Format(time.RFC3339),
			Cached: res.List.Cached, Truncated: res.List.Truncated,
			SameMinor: nonNil(g.SameMinor), SameMajor: nonNil(g.SameMajor), NewerMajor: nonNil(g.NewerMajor),
			Versions: nonNil(g.Versions), Other: nonNil(g.Other),
		})
	}
}
