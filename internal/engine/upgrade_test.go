package engine

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
)

var (
	img25     = "sha256:" + strings.Repeat("1", 64) // nginx:1.25.3, what web runs
	img27     = "sha256:" + strings.Repeat("2", 64)
	img24     = "sha256:" + strings.Repeat("3", 64)
	otherHex  = strings.Repeat("c", 64)
	upgradeTo = "nginx:1.27.3"
)

// upgradeEngine is a fake engine with the container web and four images. Its
// fields can be changed before the first request.
type upgradeEngine struct {
	podman  bool
	in      container.InspectResponse
	img     *image.InspectResponse // nil: 404
	others  []container.Summary
	inspect map[string]container.InspectResponse // other containers by id
	images  []image.Summary
	configs map[string]string // image id → config JSON
	extra   map[string]http.HandlerFunc

	mu    sync.Mutex
	calls []string // "POST /containers/create?name=web", …
	body  map[string]json.RawMessage
}

func newUpgradeEngine(t *testing.T, kind string) *upgradeEngine {
	in, img := inspectFixture(t, kind)
	prefix := ""
	if kind == "podman" {
		prefix = "docker.io/library/"
	}
	e := &upgradeEngine{podman: kind == "podman", in: in, img: &img, body: map[string]json.RawMessage{}}
	e.images = []image.Summary{
		{ID: img.ID, RepoTags: img.RepoTags},
		{ID: img24, RepoTags: []string{prefix + "nginx:1.24.0"}},
		{ID: img27, RepoTags: []string{prefix + "nginx:1.27", prefix + "nginx:1.27.3"}},
		{ID: "sha256:" + strings.Repeat("4", 64), RepoTags: []string{"redis:7", "me/nginx:9"}},
	}
	e.configs = map[string]string{
		img24: `{"Id":"` + img24 + `","Created":"2024-04-01T00:00:00Z","Config":{}}`,
		img27: `{"Id":"` + img27 + `","Created":"2026-12-02T10:00:00Z","Config":{"Healthcheck":{"Test":["CMD","true"],"Interval":90000000000,"Timeout":10000000000}}}`,
	}
	return e
}

func (e *upgradeEngine) client(t *testing.T) *Client {
	t.Helper()
	marshal := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	missing := daemonError(http.StatusNotFound, "no such thing")
	record := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var raw json.RawMessage
			_ = json.NewDecoder(r.Body).Decode(&raw)
			_, path, _ := strings.Cut(r.URL.Path, "/v1.")
			path = path[strings.Index(path, "/"):]
			e.mu.Lock()
			key := r.Method + " " + path
			if q := r.URL.RawQuery; q != "" {
				key += "?" + q
			}
			e.calls = append(e.calls, key)
			e.body[path] = raw
			e.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}
	}
	routes := map[string]http.HandlerFunc{
		"/containers/" + webHex + "/json": func(w http.ResponseWriter, _ *http.Request) { marshal(w, e.in) },
		"/containers/json": func(w http.ResponseWriter, _ *http.Request) {
			self := container.Summary{ID: webHex, Names: []string{"/web"}}
			self.HostConfig.NetworkMode = "bridge"
			marshal(w, append([]container.Summary{self}, e.others...))
		},
		"/images/json": func(w http.ResponseWriter, _ *http.Request) { marshal(w, e.images) },
		"/images/" + e.in.Image + "/json": func(w http.ResponseWriter, r *http.Request) {
			if e.img == nil {
				missing(w, r)
				return
			}
			marshal(w, e.img)
		},
		"/containers/create":             record(http.StatusCreated, `{"Id":"`+otherHex+`","Warnings":[]}`),
		"/connect":                       record(http.StatusOK, ""),
		"/rename":                        record(http.StatusNoContent, ""),
		"/containers/" + otherHex:        record(http.StatusNoContent, ""),
		"/containers/missing/json":       missing,
		"/images/" + img24 + "/json":     jsonRoute(e.configs[img24]),
		"/images/" + img27 + "/json":     jsonRoute(e.configs[img27]),
		"/containers/gone000000000/json": missing,
	}
	for id, in := range e.inspect {
		routes["/containers/"+id+"/json"] = func(w http.ResponseWriter, _ *http.Request) { marshal(w, in) }
	}
	for p, h := range e.extra {
		routes[p] = h
	}
	version, api := dockerVersionJSON, "1.47"
	if e.podman {
		version, api = podmanVersionJSON, "1.41"
	}
	path := filepath.Join(shortTempDir(t), "engine.sock")
	startFakeEngineRoutes(t, path, version, api, 0, routes)
	c := newTestClient(path)
	t.Cleanup(func() { c.Close() })
	return c
}

func summary(id, name, mode string) container.Summary {
	s := container.Summary{ID: id, Names: []string{"/" + name}}
	s.HostConfig.NetworkMode = mode
	return s
}

func TestUpgradeSource_Options(t *testing.T) {
	for _, kind := range []string{"docker", "podman"} {
		t.Run(kind, func(t *testing.T) {
			e := newUpgradeEngine(t, kind)
			src, err := e.client(t).UpgradeSource(context.Background(), webHex)
			if err != nil {
				t.Fatal(err)
			}
			if src.Blocked != nil || src.Repository != "nginx" || !src.ImageExists || src.Container.Name != "web" {
				t.Fatalf("source = %+v", src)
			}
			labels, older := []string{}, []bool{}
			for _, o := range src.Options {
				labels, older = append(labels, o.Label), append(older, o.Older)
			}
			// Newest build first, higher tag first within a build; redis and me/nginx aren't offered.
			if want := []string{"nginx:1.27.3", "nginx:1.27", "nginx:1.24.0"}; !slices.Equal(labels, want) {
				t.Fatalf("options = %v, want %v", labels, want)
			}
			if !slices.Equal(older, []bool{false, false, true}) {
				t.Errorf("older = %v", older)
			}
			if o := src.Options[0]; o.ReadyWithin != 100*time.Second || !o.HasHealth || o.SameTag {
				t.Errorf("option = %+v", o)
			}
			if kind == "podman" && src.Options[0].Ref != "docker.io/library/nginx:1.27.3" {
				t.Errorf("Ref = %q, want the engine's own name", src.Options[0].Ref)
			}
		})
	}
}

// After a fresh pull the tag names a new image and the old one has no tags.
func TestUpgradeSource_RepulledSameTag(t *testing.T) {
	e := newUpgradeEngine(t, "docker")
	e.in.Config.Image = "nginx"
	e.img.RepoTags = nil
	e.images = []image.Summary{{ID: img25}, {ID: img27, RepoTags: []string{"nginx:latest"}}}
	src, err := e.client(t).UpgradeSource(context.Background(), webHex)
	if err != nil {
		t.Fatal(err)
	}
	if src.Label != "nginx:latest" || len(src.Options) != 1 || !src.Options[0].SameTag {
		t.Fatalf("source = %+v", src)
	}
}

func TestUpgradeSource_Repository(t *testing.T) {
	for name, tc := range map[string]struct {
		ref  string
		tags []string
		repo string
	}{
		"digest":          {"nginx@sha256:" + strings.Repeat("9", 64), nil, "nginx"},
		"tag and digest":  {"docker.io/library/nginx:1.25@sha256:" + strings.Repeat("9", 64), nil, "nginx"},
		"id with a tag":   {img25, []string{"nginx:1.25.3"}, "nginx"},
		"id without tags": {img25, nil, ""},
	} {
		e := newUpgradeEngine(t, "docker")
		e.in.Config.Image, e.img.RepoTags = tc.ref, tc.tags
		src, err := e.client(t).UpgradeSource(context.Background(), webHex)
		if err != nil || src.Repository != tc.repo || (tc.repo == "") != (len(src.Options) == 0) {
			t.Errorf("%s: repository %q, %d options (%v), want %q", name, src.Repository, len(src.Options), err, tc.repo)
		}
	}
}

func TestUpgradeSource_Blocked(t *testing.T) {
	label := func(e *upgradeEngine, k, v string) { e.in.Config.Labels[k] = v }
	for name, tc := range map[string]struct {
		kind   string
		change func(*upgradeEngine)
		want   *BlockedError
	}{
		"auto_remove":    {"docker", func(e *upgradeEngine) { e.in.HostConfig.AutoRemove = true }, &BlockedError{Code: "auto_remove"}},
		"swarm":          {"docker", func(e *upgradeEngine) { label(e, "com.docker.swarm.service.name", "web") }, &BlockedError{Code: "swarm"}},
		"systemd":        {"podman", func(e *upgradeEngine) { label(e, "PODMAN_SYSTEMD_UNIT", "web.service") }, &BlockedError{Code: "systemd"}},
		"podman-compose": {"podman", func(e *upgradeEngine) { label(e, "PODMAN_SYSTEMD_UNIT", "podman-compose@blog.service") }, nil},
		"pod_network":    {"podman", func(e *upgradeEngine) { e.in.HostConfig.NetworkMode = "container:infra" }, &BlockedError{Code: "pod_network"}},
		"shared_network by id": {"docker", func(e *upgradeEngine) {
			e.others = []container.Summary{summary(otherHex, "vpn-client", "container:"+webHex)}
		}, &BlockedError{Code: "shared_network", Detail: "vpn-client"}},
		"shared_network by name": {"docker", func(e *upgradeEngine) {
			e.others = []container.Summary{summary(otherHex, "vpn-client", "container:web")}
		}, &BlockedError{Code: "shared_network", Detail: "vpn-client"}},
		"shared_network without HostConfig": {"podman", func(e *upgradeEngine) {
			e.others = []container.Summary{summary("gone000000000", "gone", ""), summary(otherHex, "vpn-client", "")}
			e.inspect = map[string]container.InspectResponse{otherHex: {ID: otherHex, HostConfig: &container.HostConfig{NetworkMode: "container:" + webHex}}}
		}, &BlockedError{Code: "shared_network", Detail: "vpn-client"}},
		"another container's network": {"docker", func(e *upgradeEngine) {
			e.others = []container.Summary{summary(otherHex, "vpn-client", "container:web2")}
		}, nil},
		"old_exists": {"docker", func(e *upgradeEngine) {
			e.others = []container.Summary{summary(otherHex, "web-dctri-old", "bridge")}
		}, &BlockedError{Code: "old_exists", Detail: "web-dctri-old"}},
		"image_missing": {"docker", func(e *upgradeEngine) { e.img = nil }, &BlockedError{Code: "image_missing"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newUpgradeEngine(t, tc.kind)
			tc.change(e)
			c := e.client(t)
			src, err := c.UpgradeSource(context.Background(), webHex)
			if err != nil {
				t.Fatal(err)
			}
			if (src.Blocked == nil) != (tc.want == nil) || (tc.want != nil && *src.Blocked != *tc.want) {
				t.Fatalf("Blocked = %v, want %v", src.Blocked, tc.want)
			}
			if tc.want == nil {
				return
			}
			var blocked *BlockedError
			if _, err := c.PlanUpgrade(context.Background(), webHex, upgradeTo, img27); !errors.As(err, &blocked) || *blocked != *tc.want {
				t.Errorf("PlanUpgrade err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestUpgradeSource_NotRunning(t *testing.T) {
	e := newUpgradeEngine(t, "docker")
	e.in.State.Status = "exited"
	src, err := e.client(t).UpgradeSource(context.Background(), webHex)
	if !errors.Is(err, ErrNotRunning) || src.Container.Name != "web" {
		t.Fatalf("source = %+v, err = %v", src, err)
	}
}

func TestPlanUpgrade_ImageChanged(t *testing.T) {
	c := newUpgradeEngine(t, "docker").client(t)
	for _, target := range [][2]string{{upgradeTo, img24}, {"nginx:9", img27}, {"nginx:1.25.3", img25}} {
		if _, err := c.PlanUpgrade(context.Background(), webHex, target[0], target[1]); !errors.Is(err, ErrImageChanged) {
			t.Errorf("%v: err = %v, want ErrImageChanged", target, err)
		}
	}
	if _, err := c.PlanUpgrade(context.Background(), "missing", upgradeTo, img27); !errors.Is(err, ErrContainerNotFound) {
		t.Errorf("err = %v, want ErrContainerNotFound", err)
	}
}

func TestCreateFromPlan_ConnectsNetworksBeforeStart(t *testing.T) {
	e := newUpgradeEngine(t, "docker")
	c := e.client(t)
	plan, err := c.PlanUpgrade(context.Background(), webHex, upgradeTo, img27)
	if err != nil {
		t.Fatal(err)
	}
	if plan.OldName != "web-dctri-old" {
		t.Errorf("OldName = %q", plan.OldName)
	}
	id, err := c.CreateFromPlan(context.Background(), plan)
	if err != nil || id != otherHex {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if want := []string{"POST /containers/create?name=web", "POST /networks/admin_net/connect"}; !slices.Equal(e.calls, want) {
		t.Fatalf("calls = %v, want %v", e.calls, want)
	}
	var req struct {
		Image            string
		Env              []string
		NetworkingConfig struct{ EndpointsConfig map[string]any }
	}
	if err := json.Unmarshal(e.body["/containers/create"], &req); err != nil {
		t.Fatal(err)
	}
	if len(req.NetworkingConfig.EndpointsConfig) != 1 || req.NetworkingConfig.EndpointsConfig["blog_net"] == nil || req.Image != upgradeTo {
		t.Errorf("create request = %+v", req)
	}
}

func TestCreateFromPlan_ConnectFailureReturnsID(t *testing.T) {
	e := newUpgradeEngine(t, "docker")
	e.extra = map[string]http.HandlerFunc{"/connect": daemonError(http.StatusForbidden, "address already in use")}
	c := e.client(t)
	plan, err := c.PlanUpgrade(context.Background(), webHex, upgradeTo, img27)
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.CreateFromPlan(context.Background(), plan)
	var ae *ActionError
	if id != otherHex || !errors.As(err, &ae) || ae.Message != "network admin_net: address already in use" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
}

func TestForceRemoveContainer_KeepsVolumes(t *testing.T) {
	e := newUpgradeEngine(t, "docker")
	if err := e.client(t).ForceRemoveContainer(context.Background(), otherHex); err != nil {
		t.Fatal(err)
	}
	if want := []string{"DELETE /containers/" + otherHex + "?force=1"}; !slices.Equal(e.calls, want) {
		t.Fatalf("calls = %v, want %v (no v=1)", e.calls, want)
	}
}

func TestRenameContainer(t *testing.T) {
	e := newUpgradeEngine(t, "docker")
	if err := e.client(t).RenameContainer(context.Background(), otherHex, "web"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"POST /containers/" + otherHex + "/rename?name=web"}; !slices.Equal(e.calls, want) {
		t.Fatalf("calls = %v, want %v", e.calls, want)
	}
}

func TestProbeContainer(t *testing.T) {
	c := newUpgradeEngine(t, "docker").client(t)
	p, err := c.ProbeContainer(context.Background(), webHex)
	if err != nil || p != (ContainerProbe{ID: webHex, Name: "web", ImageID: img25, State: "running", Health: "healthy"}) {
		t.Fatalf("probe = %+v, err = %v", p, err)
	}
	if _, err := c.ProbeContainer(context.Background(), "missing"); !errors.Is(err, ErrContainerNotFound) {
		t.Errorf("err = %v, want ErrContainerNotFound", err)
	}
}

func TestContainerLogTail(t *testing.T) {
	frame := func(stream byte, s string) []byte {
		h := []byte{stream, 0, 0, 0, 0, 0, 0, 0}
		binary.BigEndian.PutUint32(h[4:], uint32(len(s)))
		return append(h, s...)
	}
	var many bytes.Buffer
	for i := range 60 {
		many.Write(frame(1, fmt.Sprintf("line %d\n", i)))
	}
	for name, tc := range map[string]struct {
		tty   bool
		raw   []byte
		check func(string) bool
	}{
		"both streams": {false, append(frame(1, "out\n"), frame(2, "err\n")...), func(s string) bool { return s == "out\nerr" }},
		"tty":          {true, []byte("a\r\nb\r\n"), func(s string) bool { return s == "a\nb" }},
		"none":         {false, nil, func(s string) bool { return s == "" }},
		"50 lines": {false, many.Bytes(), func(s string) bool {
			l := strings.Split(s, "\n")
			return len(l) == 50 && l[0] == "line 10" && l[49] == "line 59"
		}},
		"16 KiB": {true, []byte(strings.Repeat("é", 20000)), func(s string) bool {
			return len(s) <= 16<<10 && len(s) > 16000 && strings.Trim(s, "é") == ""
		}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newUpgradeEngine(t, "docker")
			e.in.Config.Tty = tc.tty
			var tail string
			e.extra = map[string]http.HandlerFunc{"/logs": func(w http.ResponseWriter, r *http.Request) {
				tail = r.URL.Query().Get("tail")
				_, _ = w.Write(tc.raw)
			}}
			got, err := e.client(t).ContainerLogTail(context.Background(), webHex, 50)
			if err != nil || !tc.check(got) || tail != "50" {
				t.Fatalf("log = %.200q (%d bytes), tail = %q, err = %v", got, len(got), tail, err)
			}
		})
	}
}
