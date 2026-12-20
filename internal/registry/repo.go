package registry

import (
	"errors"
	"fmt"
	"strings"

	"github.com/distribution/reference"
)

// Repo is one repository on a supported registry.
type Repo struct {
	Host  string // "docker.io", "ghcr.io", "quay.io"
	API   string // base URL of the distribution API, e.g. "https://registry-1.docker.io"
	Path  string // "library/nginx", "home-assistant/home-assistant"
	Label string // "Docker Hub", "ghcr.io", "quay.io"
}

// Key is the cache key: Host + "/" + Path.
func (r Repo) Key() string { return r.Host + "/" + r.Path }

// Short is the familiar form for messages: "nginx", "acme/api",
// "ghcr.io/owner/name".
func (r Repo) Short() string {
	if r.Host == "docker.io" {
		return strings.TrimPrefix(r.Path, "library/")
	}
	return r.Key()
}

// ErrInvalidRef is returned by Resolve for a reference that doesn't parse or
// carries no tag.
var ErrInvalidRef = errors.New("invalid image reference")

// UnsupportedError is returned by Resolve for a registry outside the allowlist.
type UnsupportedError struct{ Host string }

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("registry %s is not supported", e.Host)
}

// supported maps a normalised registry host to its API base URL and label.
var supported = map[string]struct{ api, label string }{
	"docker.io": {"https://registry-1.docker.io", "Docker Hub"},
	"ghcr.io":   {"https://ghcr.io", "ghcr.io"},
	"quay.io":   {"https://quay.io", "quay.io"},
}

// authHosts are the token realm hosts the production client may call.
var authHosts = []string{"auth.docker.io", "ghcr.io", "quay.io"}

// Resolve parses "nginx:1.25.3" or "docker.io/library/nginx:1.25.3" into its
// repository and tag. ErrInvalidRef if it doesn't parse or has no tag (a
// digest-only reference); *UnsupportedError for other registries.
func Resolve(ref string) (Repo, string, error) {
	named, err := reference.ParseNormalizedNamed(strings.TrimSpace(ref))
	if err != nil {
		return Repo{}, "", ErrInvalidRef
	}
	tagged, ok := named.(reference.Tagged)
	if !ok {
		return Repo{}, "", ErrInvalidRef
	}
	host := reference.Domain(named)
	s, ok := supported[host]
	if !ok {
		return Repo{}, "", &UnsupportedError{Host: host}
	}
	return Repo{Host: host, API: s.api, Path: reference.Path(named), Label: s.label}, tagged.Tag(), nil
}
