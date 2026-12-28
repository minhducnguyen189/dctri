package engine

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/api/types/image"
)

// removeEngine fakes one image and records the DELETEs it gets.
type removeEngine struct {
	mu      sync.Mutex
	deleted []string
}

func (e *removeEngine) client(t *testing.T, tags, containers string, del http.HandlerFunc) *Client {
	t.Helper()
	hexID := strings.TrimPrefix(nginxID, "sha256:")
	record := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			http.NotFound(w, r)
			return
		}
		if f := r.URL.Query().Get("force"); f != "" && f != "0" {
			t.Errorf("force = %q, want never forced", f)
		}
		_, name, _ := strings.Cut(r.URL.Path, "/images/")
		e.mu.Lock()
		e.deleted = append(e.deleted, name)
		e.mu.Unlock()
		del(w, r)
	}
	return actionClient(t, map[string]http.HandlerFunc{
		hexID + "/json":      jsonRoute(`{"Id":"` + nginxID + `","RepoTags":` + tags + `}`),
		"/containers/json":   jsonRoute(containers),
		"/images/" + nginxID: record,
		"/images/nginx:1":    record,
		"/images/nginx:2":    record,
	})
}

func TestRemoveImage(t *testing.T) {
	hexID := strings.TrimPrefix(nginxID, "sha256:")
	ok := jsonRoute(`[]`)
	for _, c := range []struct {
		name, tags, containers string
		del                    http.HandlerFunc
		want                   []string
		err                    error
	}{
		{"untagged", `[]`, `[]`, ok, []string{nginxID}, nil},
		{"podman placeholder", `["<none>:<none>"]`, `[]`, ok, []string{nginxID}, nil},
		{"one name", `["nginx:1"]`, `[]`, ok, []string{nginxID}, nil},
		{"several names", `["nginx:1","nginx:2","nginx:3"]`, `[]`, ok, []string{"nginx:1", "nginx:2", nginxID}, nil},
		{"used by a stopped container", `["nginx:1","nginx:2"]`, `[{"Id":"c1","ImageID":"` + nginxID + `","State":"exited"}]`, ok, nil, ErrImageInUse},
	} {
		t.Run(c.name, func(t *testing.T) {
			var e removeEngine
			err := e.client(t, c.tags, c.containers, c.del).RemoveImage(context.Background(), hexID)
			if !errors.Is(err, c.err) {
				t.Fatalf("err = %v, want %v", err, c.err)
			}
			if !reflect.DeepEqual(e.deleted, c.want) {
				t.Errorf("deleted = %v, want %v", e.deleted, c.want)
			}
		})
	}
}

func TestRemoveImage_Errors(t *testing.T) {
	hexID := strings.TrimPrefix(nginxID, "sha256:")
	var e removeEngine
	err := e.client(t, `[]`, `[]`, daemonError(409, "image has dependent child images")).RemoveImage(context.Background(), hexID)
	var ae *ActionError
	if !errors.As(err, &ae) || ae.Message != "image has dependent child images" {
		t.Errorf("err = %#v, want the engine's message", err)
	}
	gone := actionClient(t, map[string]http.HandlerFunc{hexID + "/json": daemonError(404, "No such image")})
	if err := gone.RemoveImage(context.Background(), hexID); !errors.Is(err, ErrImageNotFound) {
		t.Errorf("err = %v, want ErrImageNotFound", err)
	}
}

func TestPruneImages(t *testing.T) {
	var mu sync.Mutex
	pruned := ""
	c := actionClient(t, map[string]http.HandlerFunc{
		"/images/json": func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if pruned == "" {
				jsonRoute(`[{"Id":"sha256:a"},{"Id":"sha256:b"},{"Id":"sha256:c"}]`)(w, r)
				return
			}
			jsonRoute(`[{"Id":"sha256:a"}]`)(w, r)
		},
		"/images/prune": func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			pruned = r.URL.Query().Get("filters")
			mu.Unlock()
			jsonRoute(`{"ImagesDeleted":[{"Deleted":"b"},{"Deleted":"c"},{"Deleted":"layer"}],"SpaceReclaimed":42}`)(w, r)
		},
	})
	got, err := c.PruneImages(context.Background())
	if err != nil || got != (PruneResult{Removed: 2, Reclaimed: 42}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if pruned != `{"dangling":{"true":true}}` {
		t.Errorf("filters = %s, want untagged images only", pruned)
	}
}

func TestToImages_DigestName(t *testing.T) {
	const ref = "postgres@sha256:3a42"
	for name, c := range map[string]struct {
		s    image.Summary
		want string
	}{
		"podman":   {image.Summary{ID: "a", RepoTags: []string{ref}}, ref},
		"docker":   {image.Summary{ID: "a", RepoDigests: []string{ref}}, ref},
		"tagged":   {image.Summary{ID: "a", RepoTags: []string{"postgres:17"}, RepoDigests: []string{ref}}, ""},
		"nameless": {image.Summary{ID: "a", RepoTags: []string{"<none>:<none>"}, RepoDigests: []string{"<none>@<none>"}}, ""},
	} {
		if got := toImages([]image.Summary{c.s}, nil)[0].Digest; got != c.want {
			t.Errorf("%s: Digest = %q, want %q", name, got, c.want)
		}
	}
}
