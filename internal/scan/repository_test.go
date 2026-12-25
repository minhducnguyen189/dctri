package scan

import (
	"strings"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

func TestRepository(t *testing.T) {
	for ref, want := range map[string]string{
		"nginx:1.27":             "nginx",
		"library/nginx:1":        "library/nginx",
		"localhost:5000/app:1.0": "localhost:5000/app",
		"localhost:5000/app":     "localhost:5000/app",
		"nginx":                  "nginx",
		"":                       "",
	} {
		if got := Repository(ref); got != want {
			t.Errorf("Repository(%q) = %q, want %q", ref, got, want)
		}
	}
}

func TestValidRepository(t *testing.T) {
	for _, repo := range []string{"nginx", "ghcr.io/a/b", "localhost:5000/app", strings.Repeat("a", 255)} {
		if !ValidRepository(repo) {
			t.Errorf("ValidRepository(%q) = false, want true", repo)
		}
	}
	for _, repo := range []string{"", "nginx:1.27", "a b", "a\tb", "nginx@sha256:abc", strings.Repeat("a", 256)} {
		if ValidRepository(repo) {
			t.Errorf("ValidRepository(%q) = true, want false", repo)
		}
	}
}

func TestTagRef(t *testing.T) {
	tag := func(repo, tag string) engine.ImageTag { return engine.ImageTag{Repository: repo, Tag: tag} }
	for want, tags := range map[string][]engine.ImageTag{
		"":           nil,
		"nginx:1.9":  {tag("nginx", "1.27"), tag("nginx", "1.9")}, // natural order
		"app:latest": {tag("nginx", "1"), tag("app", "latest")},
	} {
		if got := TagRef(tags); got != want {
			t.Errorf("TagRef(%v) = %q, want %q", tags, got, want)
		}
	}
}
