package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/jsonstream"
)

func replay(t *testing.T, name string) *pullTracker {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tr := &pullTracker{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var m jsonstream.Message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		tr.add(m)
	}
	return tr
}

func TestPullTrackerDocker(t *testing.T) {
	tr := replay(t, "pull-docker.jsonl")
	p := tr.progress()
	// Three layers ("Pulling from" carries the tag as its id and isn't one);
	// the extract progress doesn't reset the downloaded bytes.
	want := PullProgress{Current: 41_629_000, Total: 41_629_000, Layers: 3, LayersDone: 3}
	if p != want || !tr.downloaded {
		t.Fatalf("progress = %+v downloaded=%v, want %+v downloaded", p, tr.downloaded, want)
	}
}

func TestPullTrackerDockerMidway(t *testing.T) {
	tr := &pullTracker{}
	for _, m := range []jsonstream.Message{
		{ID: "a", Status: "Already exists"},
		{ID: "b", Status: "Pulling fs layer"},
		{ID: "b", Status: "Downloading", Progress: &jsonstream.Progress{Current: 112, Total: 187}},
	} {
		tr.add(m)
	}
	if p := tr.progress(); p != (PullProgress{Current: 112, Total: 187, Layers: 2, LayersDone: 1}) {
		t.Fatalf("progress = %+v", p)
	}
}

// Recorded from Podman 5's compat API (alpine:3.21): sizes for some layers
// only, no "Pull complete".
func TestPullTrackerPodman(t *testing.T) {
	tr := replay(t, "pull-podman.jsonl")
	p := tr.progress()
	if p.Layers != 2 || p.LayersDone != 2 || p.Total != 3_625_402 || p.Current != 3_625_402 || !tr.downloaded {
		t.Fatalf("progress = %+v downloaded=%v", p, tr.downloaded)
	}
}

func TestPullTrackerPodmanUpToDate(t *testing.T) {
	tr := replay(t, "pull-podman-uptodate.jsonl")
	if tr.downloaded {
		t.Fatal("an up-to-date pull reported a download")
	}
	if p := tr.progress(); p.Layers != 2 || p.LayersDone != 2 || p.Total != 0 {
		t.Fatalf("progress = %+v", p)
	}
}

func TestClassifyPull(t *testing.T) {
	for msg, want := range map[string]PullCode{
		"manifest unknown: manifest unknown":                                                           PullNotFound,
		"manifest for nginx:1.29.0 not found: manifest unknown: manifest unknown":                      PullNotFound,
		"toomanyrequests: You have reached your unauthenticated pull rate limit.":                      PullRateLimited,
		"pull access denied for acme/private, repository does not exist or may require 'docker login'": PullUnauthorized,
		"unauthorized: authentication required":                                                        PullUnauthorized,
		`Get "https://registry-1.docker.io/v2/": dial tcp: lookup registry-1.docker.io: no such host`:  PullUnreachable,
		"write /var/lib/docker/tmp/x: no space left on device":                                         PullNoSpace,
		"something odd": PullFailed,
	} {
		if got := classifyPull(msg); got.Code != want || got.Message != msg {
			t.Errorf("classifyPull(%q) = %+v, want %s", msg, got, want)
		}
	}
}

func streamRoute(t *testing.T, fixture string) http.HandlerFunc {
	body, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}
}

func TestPullImageAgainstFakeEngine(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	var gotQuery string
	stream := streamRoute(t, "pull-docker.jsonl")
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, map[string]http.HandlerFunc{
		"/images/create":            func(w http.ResponseWriter, r *http.Request) { gotQuery = r.URL.RawQuery; stream(w, r) },
		"/images/nginx:1.27.3/json": jsonRoute(`{"Id":"` + nginxID + `","RepoTags":["nginx:1.27.3"],"Size":187000000}`),
	})
	c := newTestClient(path)
	defer c.Close()
	var last PullProgress
	calls := 0
	res, err := c.PullImage(context.Background(), "nginx:1.27.3", func(p PullProgress) { last = p; calls++ })
	if err != nil {
		t.Fatal(err)
	}
	if res != (PullResult{ImageID: nginxID, Size: 187000000, Downloaded: true}) {
		t.Fatalf("result = %+v", res)
	}
	if calls == 0 || last.LayersDone != 3 {
		t.Fatalf("progress calls=%d last=%+v", calls, last)
	}
	if !strings.Contains(gotQuery, "fromImage=docker.io%2Flibrary%2Fnginx") || !strings.Contains(gotQuery, "tag=1.27.3") {
		t.Fatalf("query = %s", gotQuery)
	}
}

func TestPullImageErrorInStream(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, map[string]http.HandlerFunc{
		"/images/create": streamRoute(t, "pull-docker-ratelimit.jsonl"),
	})
	c := newTestClient(path)
	defer c.Close()
	_, err := c.PullImage(context.Background(), "nginx:1.27.3", nil)
	var pe *PullError
	if !errors.As(err, &pe) || pe.Code != PullRateLimited {
		t.Fatalf("err = %v, want rate_limited PullError", err)
	}
}

// Podman answers a missing tag with HTTP 404 before any stream.
func TestPullImageNotFound(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "podman.sock")
	startFakeEngineRoutes(t, path, podmanVersionJSON, "1.41", 0, map[string]http.HandlerFunc{
		"/images/create": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"manifest unknown: manifest unknown"}`))
		},
	})
	c := newTestClient(path)
	defer c.Close()
	_, err := c.PullImage(context.Background(), "alpine:0.0.0", nil)
	var pe *PullError
	if !errors.As(err, &pe) || pe.Code != PullNotFound || !strings.Contains(pe.Message, "manifest unknown") {
		t.Fatalf("err = %v, want not_found PullError", err)
	}
}

func TestPullImageUnavailable(t *testing.T) {
	c := newTestClient(filepath.Join(shortTempDir(t), "missing.sock"))
	defer c.Close()
	if _, err := c.PullImage(context.Background(), "nginx:1.27.3", nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestLocalImageID_Found(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	routes := map[string]http.HandlerFunc{
		"/images/nginx:1.27.3/json": jsonRoute(`{"Id":"` + nginxID + `","RepoTags":["nginx:1.27.3"]}`),
	}
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, routes)
	c := newTestClient(path)
	defer c.Close()

	id, ok, err := c.LocalImageID(context.Background(), "nginx:1.27.3")
	if err != nil || !ok || id != nginxID {
		t.Fatalf("LocalImageID = %q, %v, %v; want %s", id, ok, err, nginxID)
	}
}

func TestLocalImageID_NotFound(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	routes := map[string]http.HandlerFunc{
		"/json": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"No such image: nginx:9"}`))
		},
	}
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, routes)
	c := newTestClient(path)
	defer c.Close()

	id, ok, err := c.LocalImageID(context.Background(), "nginx:9")
	if err != nil || ok || id != "" {
		t.Fatalf("LocalImageID = %q, %v, %v; want not found", id, ok, err)
	}
}
