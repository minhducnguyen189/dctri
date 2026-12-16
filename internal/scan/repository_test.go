package scan

import (
	"strings"
	"testing"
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
