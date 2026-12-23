package engine

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

const (
	nginxHex = "a8758716bb6aa4d90071160d27028fe4eaee7ce8166221a97d30440c8eac2be6"

	dockerCtrListJSON = `[
	 {"Id":"c1","Names":["/web"],"Image":"nginx:1.25.3","ImageID":"` + nginxID + `","State":"running","Status":"Up 3 days",
	  "Created":1733212800,"Labels":{"com.docker.compose.project":"blog"},
	  "Ports":[{"IP":"0.0.0.0","PrivatePort":80,"PublicPort":8080,"Type":"tcp"},{"IP":"::","PrivatePort":80,"PublicPort":8080,"Type":"tcp"},{"PrivatePort":443,"Type":"tcp"}]},
	 {"Id":"c2","Names":["/Backup"],"Image":"a8758716bb6a","ImageID":"` + nginxID + `","State":"paused","Status":"Up 5 days (Paused)","Created":1733000000,"Labels":{}},
	 {"Id":"c3","Names":["/old-redis"],"Image":"redis","ImageID":"sha256:gone00000000","State":"exited","Status":"Exited (0) 3 weeks ago","Created":0}]`
)

// AC 1, 3, 4: fields mapped, compose label read, image existence and display
// name resolved against the local images; sorted by name.
func TestListContainers_MapsFields(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, imageRoutes(dockerImagesJSON, dockerCtrListJSON))
	c := newTestClient(path)
	defer c.Close()

	got, err := c.ListContainers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Container{
		{ID: "c2", Name: "Backup", Image: "nginx:1.25.3", ImageID: nginxID, ImageExists: true, State: "paused",
			Status: "Up 5 days (Paused)", Ports: []string{}, Created: time.Unix(1733000000, 0).UTC()},
		{ID: "c3", Name: "old-redis", Image: "redis:latest", ImageID: "sha256:gone00000000", ImageExists: false, State: "exited",
			Status: "Exited (0) 3 weeks ago", Ports: []string{}},
		{ID: "c1", Name: "web", Image: "nginx:1.25.3", ImageID: nginxID, ImageExists: true, State: "running",
			Status: "Up 3 days", Ports: []string{"0.0.0.0:8080→80"}, ComposeProject: "blog", Created: time.Unix(1733212800, 0).UTC()},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// Podman sends fully qualified names; old Podman leaves ImageID empty and
// puts the ID in Image.
func TestListContainers_PodmanShapes(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "podman.sock")
	ctrs := `[{"Id":"p1","Names":["web"],"Image":"docker.io/library/nginx:latest","ImageID":"` + nginxID + `","State":"running"},
	 {"Id":"p2","Names":["old"],"Image":"` + nginxID + `","State":"created"}]`
	startFakeEngineRoutes(t, path, podmanVersionJSON, "1.41", 0, imageRoutes(podmanImagesJSON, ctrs))
	c := newTestClient(path)
	defer c.Close()

	got, err := c.ListContainers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d", len(got))
	}
	if got[1].Name != "web" || got[1].Image != "nginx:latest" || !got[1].ImageExists {
		t.Errorf("podman row = %+v", got[1])
	}
	if got[0].ImageID != nginxID || !got[0].ImageExists || got[0].Image != "nginx:latest" {
		t.Errorf("no-ImageID row = %+v, want ID from Image and its first tag", got[0])
	}
}

func TestListContainers_Empty(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, imageRoutes("[]", "[]"))
	c := newTestClient(path)
	defer c.Close()

	got, err := c.ListContainers(context.Background())
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("got %#v, %v; want a non-nil empty slice", got, err)
	}
}

func TestListContainers_Unavailable(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	f := startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, imageRoutes(dockerImagesJSON, dockerCtrListJSON))
	c := newTestClient(path)
	defer c.Close()

	if _, err := c.ListContainers(context.Background()); err != nil {
		t.Fatalf("first: %v", err)
	}
	f.Close()
	if _, err := c.ListContainers(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("after stop: err = %v, want ErrUnavailable", err)
	}
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, imageRoutes(dockerImagesJSON, "[]"))
	if got, err := c.ListContainers(context.Background()); err != nil || len(got) != 0 {
		t.Fatalf("after restart: %v %v", got, err)
	}
}

func TestImageDetail_Found(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	var inspected atomic.Value
	routes := map[string]http.HandlerFunc{
		nginxHex + "/json": func(w http.ResponseWriter, r *http.Request) {
			inspected.Store(r.URL.Path)
			jsonRoute(`{"Id":"`+nginxID+`","RepoTags":["nginx:1.25.3","nginx:1.25","nginx:1.25","nginx@sha256:abcd"],"Size":187000000,"Created":"2026-11-28T10:00:00.123456789Z"}`)(w, r)
		},
		"/containers/json": jsonRoute(`[
		 {"Id":"c9","Names":["/web-staging"],"ImageID":"` + nginxID + `","State":"exited"},
		 {"Id":"c1","Names":["/web"],"ImageID":"` + nginxID + `","State":"running"},
		 {"Id":"c5","Names":["/old"],"Image":"` + nginxID + `","State":"created"},
		 {"Id":"c7","Names":["/db"],"ImageID":"sha256:other","State":"running"}]`),
	}
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, routes)
	c := newTestClient(path)
	defer c.Close()

	got, err := c.ImageDetail(context.Background(), nginxHex)
	if err != nil {
		t.Fatal(err)
	}
	want := ImageDetail{
		ID: nginxID, Tags: []ImageTag{{"nginx", "1.25.3"}, {"nginx", "1.25"}}, Size: 187000000,
		Created: time.Date(2026, 11, 28, 10, 0, 0, 123456789, time.UTC),
		Containers: []ContainerRef{
			{ID: "c5", Name: "old", State: "created"},
			{ID: "c1", Name: "web", State: "running"},
			{ID: "c9", Name: "web-staging", State: "exited"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if p, _ := inspected.Load().(string); !strings.HasSuffix(p, "/images/sha256:"+nginxHex+"/json") {
		t.Errorf("inspected %q, want the sha256:-prefixed ID", p)
	}
}

// 404 from the engine is ErrImageNotFound and keeps the connection.
func TestImageDetail_NotFound(t *testing.T) {
	path := filepath.Join(shortTempDir(t), "docker.sock")
	var versions atomic.Int32
	routes := map[string]http.HandlerFunc{
		"/json": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"No such image: ` + nginxHex + `"}`))
		},
		"/version": func(w http.ResponseWriter, _ *http.Request) {
			versions.Add(1)
			jsonRoute(dockerVersionJSON)(w, nil)
		},
	}
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, routes)
	c := newTestClient(path)
	defer c.Close()

	if _, err := c.ImageDetail(context.Background(), nginxHex); !errors.Is(err, ErrImageNotFound) {
		t.Fatalf("err = %v, want ErrImageNotFound", err)
	}
	before := versions.Load()
	if _, err := c.ImageDetail(context.Background(), nginxHex); !errors.Is(err, ErrImageNotFound) {
		t.Fatalf("second: err = %v", err)
	}
	if versions.Load() != before {
		t.Error("connection was dropped after a 404")
	}
}

func TestDisplayRef(t *testing.T) {
	tests := []struct {
		ref, id string
		tags    []string
		want    string
	}{
		{"nginx:1.25", nginxID, nil, "nginx:1.25"},
		{"nginx", nginxID, nil, "nginx:latest"},
		{"docker.io/library/nginx:1.25", nginxID, nil, "nginx:1.25"},
		{"docker.io/acme/app:2", nginxID, nil, "acme/app:2"},
		{"localhost/app:dev", nginxID, nil, "localhost/app:dev"},
		{"localhost:5000/app", nginxID, nil, "localhost:5000/app:latest"},
		{"ghcr.io/home-assistant/home-assistant:2024.1", nginxID, nil, "ghcr.io/home-assistant/home-assistant:2024.1"},
		{"nginx@sha256:abcd", nginxID, nil, "nginx@sha256:abcd"},
		{"docker.io/library/postgres@sha256:3a4264520e121176619f54ff867d12774bc81e95e7b84db58d63bccdb6144b81", nginxID,
			[]string{"docker.io/library/postgres@sha256:3a4264520e121176619f54ff867d12774bc81e95e7b84db58d63bccdb6144b81"},
			"postgres@sha256:3a4264520e12"}, // Podman: only a digest in RepoTags
		{"ghcr.io/ggml-org/llama.cpp@sha256:1145e8de3111dc9358c6d8daff", nginxID,
			[]string{"ghcr.io/ggml-org/llama.cpp:server"}, "ghcr.io/ggml-org/llama.cpp:server"}, // digest ref, tagged image
		{nginxID, nginxID, []string{"<none>:<none>", "docker.io/library/nginx:1.25.3"}, "nginx:1.25.3"},
		{nginxHex[:12], nginxID, []string{"nginx:1.25.3"}, "nginx:1.25.3"},
		{nginxHex[:12], nginxID, nil, nginxHex[:12]},
		{"", nginxID, nil, nginxHex[:12]},
		{"cafe", nginxID, nil, "cafe:latest"}, // hex-looking name that isn't a prefix of the ID
	}
	for _, tt := range tests {
		if got := displayRef(tt.ref, tt.id, tt.tags); got != tt.want {
			t.Errorf("displayRef(%q, %q, %v) = %q, want %q", tt.ref, tt.id, tt.tags, got, tt.want)
		}
	}
}

func TestFormatPorts(t *testing.T) {
	ip := netip.MustParseAddr
	got := formatPorts([]container.PortSummary{
		{IP: ip("::"), PrivatePort: 80, PublicPort: 80, Type: "tcp"},
		{IP: ip("0.0.0.0"), PrivatePort: 80, PublicPort: 80, Type: "tcp"},
		{IP: ip("0.0.0.0"), PrivatePort: 443, PublicPort: 443, Type: "tcp"},
		{IP: ip("0.0.0.0"), PrivatePort: 443, PublicPort: 443, Type: "tcp"}, // exact duplicate
		{IP: ip("127.0.0.1"), PrivatePort: 53, PublicPort: 5353, Type: "udp"},
		{IP: ip("::1"), PrivatePort: 9000, PublicPort: 9000, Type: "tcp"},
		{IP: ip("::"), PrivatePort: 9090, PublicPort: 9090, Type: "tcp"}, // IPv6-only wildcard: kept
		{PrivatePort: 22, PublicPort: 2222, Type: "tcp"},                 // unset IP
		{PrivatePort: 5432, Type: "tcp"},                                 // unpublished
	})
	want := []string{"0.0.0.0:2222→22", "127.0.0.1:5353→53/udp", "0.0.0.0:80→80", "0.0.0.0:443→443", "[::1]:9000→9000", "[::]:9090→9090"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if got := formatPorts(nil); got == nil || len(got) != 0 {
		t.Errorf("formatPorts(nil) = %#v, want empty non-nil", got)
	}
}

func TestContainerName(t *testing.T) {
	if got := containerName([]string{"/web", "/alias"}, "c1"); got != "web" {
		t.Errorf("got %q", got)
	}
	if got := containerName(nil, "0123456789abcdef"); got != "0123456789ab" {
		t.Errorf("no name: got %q, want short ID", got)
	}
}

func TestContainerState_PodmanOnly(t *testing.T) {
	for in, want := range map[string]string{
		"stopping": "running", "stopped": "exited", "configured": "created", "initialized": "created",
		"unknown": "dead", "running": "running", "removing": "removing",
	} {
		if got := containerState(in); got != want {
			t.Errorf("containerState(%q) = %q, want %q", in, got, want)
		}
	}
}
