package engine

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
)

const (
	nginxID   = "sha256:a8758716bb6aa4d90071160d27028fe4eaee7ce8166221a97d30440c8eac2be6"
	danglerID = "sha256:0b1f3c9e77aa0b1f3c9e77aa0b1f3c9e77aa0b1f3c9e77aa0b1f3c9e77aa0b1f"

	// Docker: Containers -1, untagged has RepoTags [].
	dockerImagesJSON = `[
	 {"Id":"` + nginxID + `","RepoTags":["nginx:1.25.3","nginx:latest"],"RepoDigests":[],"Created":1707906067,"Size":187000000,"Containers":-1},
	 {"Id":"` + danglerID + `","RepoTags":[],"RepoDigests":[],"Created":1702972800,"Size":96400000,"Containers":-1}]`
	dockerContainersJSON = `[
	 {"Id":"c1","Image":"nginx:1.25.3","ImageID":"` + nginxID + `","State":"running"},
	 {"Id":"c2","Image":"nginx","ImageID":"` + nginxID + `","State":"exited"},
	 {"Id":"c3","Image":"redis","ImageID":"sha256:gone","State":"exited"}]`

	// Podman: fully qualified names, "<none>:<none>" or null, engine-filled Containers.
	podmanImagesJSON = `[
	 {"Id":"` + nginxID + `","RepoTags":["docker.io/library/nginx:latest","localhost:5000/team/nginx:prod"],"Created":1707906067,"Size":187000000,"Containers":9},
	 {"Id":"` + danglerID + `","RepoTags":["<none>:<none>"],"Created":0,"Size":5},
	 {"Id":"sha256:nulltags","RepoTags":null,"Created":1,"Size":1}]`
	podmanContainersJSON = `[{"Id":"c1","Image":"docker.io/library/nginx:latest","ImageID":"` + nginxID + `","State":"running"}]`
)

func jsonRoute(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}
}

func imageRoutes(images, containers string) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{"/images/json": jsonRoute(images), "/containers/json": jsonRoute(containers)}
}

// AC 1, 2: one Image per ID with all its tags, containers counted by ImageID
// (running and stopped), Docker's -1 ignored.
func TestListImages_Docker(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, imageRoutes(dockerImagesJSON, dockerContainersJSON))
	c := newTestClient(path)
	defer c.Close()

	got, err := c.ListImages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Image{
		{ID: nginxID, Tags: []ImageTag{{"nginx", "1.25.3"}, {"nginx", "latest"}}, Size: 187000000,
			Created: time.Unix(1707906067, 0).UTC(), Containers: 2},
		{ID: danglerID, Tags: []ImageTag{}, Size: 96400000, Created: time.Unix(1702972800, 0).UTC()},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestListImages_PodmanShapes(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "podman.sock")
	startFakeEngineRoutes(t, path, podmanVersionJSON, "1.41", 0, imageRoutes(podmanImagesJSON, podmanContainersJSON))
	c := newTestClient(path)
	defer c.Close()

	got, err := c.ListImages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3: %+v", len(got), got)
	}
	if want := []ImageTag{{"docker.io/library/nginx", "latest"}, {"localhost:5000/team/nginx", "prod"}}; !reflect.DeepEqual(got[0].Tags, want) {
		t.Errorf("tags = %+v, want %+v", got[0].Tags, want)
	}
	if got[0].Containers != 1 {
		t.Errorf("Containers = %d, want 1 (counted, not the engine's 9)", got[0].Containers)
	}
	if len(got[1].Tags) != 0 || len(got[2].Tags) != 0 {
		t.Errorf("<none>:<none> and null RepoTags should be untagged: %+v %+v", got[1].Tags, got[2].Tags)
	}
	if !got[1].Created.IsZero() {
		t.Errorf("Created 0 should stay zero, got %v", got[1].Created)
	}
}

func TestListImages_Unavailable(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	f := startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, imageRoutes(dockerImagesJSON, dockerContainersJSON))
	c := newTestClient(path)
	defer c.Close()

	if _, err := c.ListImages(context.Background()); err != nil {
		t.Fatalf("first: %v", err)
	}
	f.Close()
	if _, err := c.ListImages(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("after stop: err = %v, want ErrUnavailable", err)
	}
	startFakeEngineRoutes(t, path, podmanVersionJSON, "1.41", 0, imageRoutes(podmanImagesJSON, podmanContainersJSON))
	got, err := c.ListImages(context.Background())
	if err != nil {
		t.Fatalf("after restart: %v", err)
	}
	if len(got) != 3 {
		t.Errorf("len = %d, want the new engine's 3 images", len(got))
	}
}

// A cached connection to an engine that was replaced on the same path
// reconnects within the same call instead of failing once.
func TestListImages_StaleConnectionRetriesOnce(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	f := startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, imageRoutes(dockerImagesJSON, dockerContainersJSON))
	c := newTestClient(path)
	defer c.Close()
	if _, err := c.Info(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.Close()
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, imageRoutes(dockerImagesJSON, dockerContainersJSON))
	if _, err := c.ListImages(context.Background()); err != nil {
		t.Fatalf("err = %v, want success after reconnecting", err)
	}
}

func TestListImages_DaemonError(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	var versions atomic.Int32
	routes := map[string]http.HandlerFunc{
		"/images/json": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"storage driver broke"}`))
		},
		"/version": func(w http.ResponseWriter, _ *http.Request) {
			versions.Add(1)
			jsonRoute(dockerVersionJSON)(w, nil)
		},
	}
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, routes)
	c := newTestClient(path)
	defer c.Close()

	_, err := c.ListImages(context.Background())
	if err == nil || errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want a non-ErrUnavailable error", err)
	}
	before := versions.Load()
	if _, err := c.ListImages(context.Background()); err == nil {
		t.Fatal("want the error again")
	}
	if versions.Load() != before {
		t.Errorf("connection was dropped and detected again after a daemon error")
	}
}

func TestListImages_Timeout(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	slow := func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(5 * time.Second):
		case <-r.Context().Done():
		}
	}
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, map[string]http.HandlerFunc{"/images/json": slow})
	c := newTestClient(path)
	c.listTimeout = 200 * time.Millisecond
	defer c.Close()

	start := time.Now()
	if _, err := c.ListImages(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v, want about the 200ms timeout", d)
	}
}

// The lock isn't held during the list, so health checks stay fast.
func TestListImages_DoesNotBlockInfo(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	release := make(chan struct{})
	slow := func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
		jsonRoute("[]")(w, r)
	}
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0,
		map[string]http.HandlerFunc{"/images/json": slow, "/containers/json": jsonRoute("[]")})
	c := newTestClient(path)
	defer c.Close()
	if _, err := c.Info(context.Background()); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { _, err := c.ListImages(context.Background()); done <- err }()
	time.Sleep(50 * time.Millisecond) // let the list request start
	start := time.Now()
	if _, err := c.Info(context.Background()); err != nil {
		t.Fatalf("Info during list: %v", err)
	}
	if d := time.Since(start); d > 400*time.Millisecond {
		t.Errorf("Info took %v while a list was in flight", d)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("list: %v", err)
	}
}

func TestParseRepoTag(t *testing.T) {
	tests := []struct {
		in   string
		want ImageTag
		ok   bool
	}{
		{"nginx:1.25", ImageTag{"nginx", "1.25"}, true},
		{"localhost:5000/a/b:1", ImageTag{"localhost:5000/a/b", "1"}, true},
		{"docker.io/library/nginx:latest", ImageTag{"docker.io/library/nginx", "latest"}, true},
		{"<none>:<none>", ImageTag{}, false},
		{"", ImageTag{}, false},
		{"noTag", ImageTag{}, false},
		{"localhost:5000/app", ImageTag{}, false},
		{"nginx:", ImageTag{}, false},
		{"<none>:1", ImageTag{}, false},
		{"docker.io/library/postgres@sha256:3a42", ImageTag{}, false}, // Podman: digest in RepoTags
	}
	for _, tt := range tests {
		got, ok := parseRepoTag(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("parseRepoTag(%q) = %+v, %v; want %+v, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestToImages(t *testing.T) {
	imgs := []image.Summary{
		{ID: "sha256:a", RepoTags: []string{"x:1", "x:1", "x:2"}, Created: -5, Size: 10},
		{ID: "sha256:a", RepoTags: []string{"y:1"}}, // duplicate ID: merged
		{ID: "sha256:b"},
	}
	ctrs := []container.Summary{
		{ImageID: "sha256:a"},
		{Image: "sha256:b"},      // no ImageID: falls back to Image when it's a known ID
		{Image: "x:1"},           // no ImageID, not an ID: ignored
		{ImageID: "sha256:gone"}, // image not listed: ignored
	}
	got := toImages(imgs, ctrs)
	want := []Image{
		{ID: "sha256:a", Tags: []ImageTag{{"x", "1"}, {"x", "2"}, {"y", "1"}}, Size: 10, Containers: 1},
		{ID: "sha256:b", Tags: []ImageTag{}, Containers: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
