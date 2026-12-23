package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

func loadJSON(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

// inspectFixture returns the container and its image. Docker's is written
// after Docker 27's inspect; Podman's is recorded from Podman 5.7.
func inspectFixture(t *testing.T, engine string) (container.InspectResponse, image.InspectResponse) {
	t.Helper()
	var in container.InspectResponse
	var img image.InspectResponse
	loadJSON(t, "inspect-"+engine+".json", &in)
	loadJSON(t, "image-"+engine+".json", &img)
	return in, img
}

func TestCarryOver_DropsOldImageDefaults(t *testing.T) {
	in, img := inspectFixture(t, "docker")
	spec := carryOver(in, img, false)
	cfg := spec.config
	// TZ was changed by the user, so it stays.
	if want := []string{"APP=1", "TZ=UTC"}; !slices.Equal(cfg.Env, want) {
		t.Errorf("Env = %v, want %v", cfg.Env, want)
	}
	if want := map[string]string{"team": "x", "com.docker.compose.project": "blog"}; !reflect.DeepEqual(cfg.Labels, want) {
		t.Errorf("Labels = %v, want %v", cfg.Labels, want)
	}
	if cfg.Entrypoint != nil || cfg.Cmd != nil || cfg.User != "" || cfg.WorkingDir != "" || cfg.StopSignal != "" || cfg.Healthcheck != nil || cfg.Image != "" {
		t.Errorf("image defaults kept: %+v", cfg)
	}
	// 80 is published, so it stays; 9000 was exposed by the user.
	ports := []string{}
	for p := range cfg.ExposedPorts {
		ports = append(ports, p.String())
	}
	slices.Sort(ports)
	if !slices.Equal(ports, []string{"80/tcp", "9000/tcp"}) {
		t.Errorf("ExposedPorts = %v", ports)
	}
	if len(cfg.Volumes) != 1 { // /cache is the image's, /anon is attached by name
		t.Errorf("Volumes = %v, want only /extra", cfg.Volumes)
	}
	if h := spec.host; h.RestartPolicy.Name != "unless-stopped" || h.Memory != 536870912 || len(h.PortBindings) != 1 || !slices.Equal(h.CapAdd, []string{"NET_ADMIN"}) {
		t.Errorf("HostConfig not carried over: %+v", h)
	}
	// The inspected values are left alone.
	if in.Config.Image != "nginx:1.25.3" || len(in.Config.Env) != 4 {
		t.Errorf("carryOver changed its input: %+v", in.Config)
	}
}

func TestCarryOver_ChangedSettingsKept(t *testing.T) {
	in, img := inspectFixture(t, "docker")
	in.Config.Cmd = []string{"nginx-debug"}
	in.Config.User, in.Config.WorkingDir, in.Config.StopSignal = "101", "/srv", "SIGTERM"
	in.Config.Healthcheck = &container.HealthConfig{Test: []string{"CMD", "true"}, Interval: 5 * time.Second}
	cfg := carryOver(in, img, false).config
	if cfg.Entrypoint != nil || !slices.Equal(cfg.Cmd, []string{"nginx-debug"}) || cfg.User != "101" || cfg.WorkingDir != "/srv" ||
		cfg.StopSignal != "SIGTERM" || cfg.Healthcheck == nil {
		t.Errorf("changed settings lost: %+v", cfg)
	}
}

func TestCarryOver_CustomEntrypointKeepsCommand(t *testing.T) {
	in, img := inspectFixture(t, "docker")
	in.Config.Entrypoint = []string{"/my-entrypoint.sh"} // the command still equals the image's
	cfg := carryOver(in, img, false).config
	if !slices.Equal(cfg.Entrypoint, []string{"/my-entrypoint.sh"}) || !slices.Equal(cfg.Cmd, []string{"nginx", "-g", "daemon off;"}) {
		t.Errorf("entrypoint %v, command %v", cfg.Entrypoint, cfg.Cmd)
	}
}

func TestCarryOver_DisabledHealthcheckKept(t *testing.T) {
	in, img := inspectFixture(t, "docker")
	in.Config.Healthcheck = &container.HealthConfig{Test: []string{"NONE"}}
	if h := carryOver(in, img, false).config.Healthcheck; h == nil || h.Test[0] != "NONE" {
		t.Errorf("Healthcheck = %+v, want NONE", h)
	}
}

func TestCarryOver_AnonymousVolumeReattachedByName(t *testing.T) {
	in, img := inspectFixture(t, "docker")
	host := carryOver(in, img, false).host
	want := []mount.Mount{
		{Type: mount.TypeVolume, Source: strings.Repeat("b", 64), Target: "/nosource", ReadOnly: true}, // --mount without a source
		{Type: mount.TypeTmpfs, Target: "/scratch"},
		{Type: mount.TypeVolume, Source: strings.Repeat("a", 64), Target: "/anon"}, // -v /anon
	}
	if !reflect.DeepEqual(host.Mounts, want) {
		t.Errorf("Mounts = %+v\nwant %+v", host.Mounts, want)
	}
	if want := []string{"blog_data:/named", "/srv/conf:/host:ro"}; !slices.Equal(host.Binds, want) {
		t.Errorf("Binds = %v, want %v", host.Binds, want)
	}

	in.HostConfig.Mounts = nil // a read-only anonymous volume only Mounts lists
	host = carryOver(in, img, false).host
	if i := slices.IndexFunc(host.Mounts, func(m mount.Mount) bool { return m.Target == "/nosource" }); i < 0 || !host.Mounts[i].ReadOnly {
		t.Errorf("read-only volume: Mounts = %+v", host.Mounts)
	}

	// Podman lists anonymous volumes in Binds, already by name.
	in, img = inspectFixture(t, "podman")
	host = carryOver(in, img, true).host
	if len(host.Mounts) != 0 || len(host.Binds) != 3 {
		t.Errorf("Podman: Mounts = %+v, Binds = %v", host.Mounts, host.Binds)
	}
}

func TestCarryOver_NetworksAliasesStaticIP(t *testing.T) {
	in, img := inspectFixture(t, "docker")
	spec := carryOver(in, img, false)
	if len(spec.endpoints) != 2 || !spec.primary || spec.endpoints[0].network != "blog_net" || spec.endpoints[1].network != "admin_net" {
		t.Fatalf("endpoints = %+v primary %v, want blog_net first", spec.endpoints, spec.primary)
	}
	s := spec.endpoints[0].settings
	if !slices.Equal(s.Aliases, []string{"web1"}) || s.IPAMConfig == nil || s.IPAMConfig.IPv4Address.String() != "172.30.0.9" || s.GwPriority != 5 {
		t.Errorf("blog_net = %+v", s)
	}
	if len(s.MacAddress) != 0 || s.IPAddress.IsValid() || s.NetworkID != "" {
		t.Errorf("runtime values sent back: %+v", s)
	}

	// On the default bridge plus another network, the bridge stays the main one.
	in.HostConfig.NetworkMode = "default"
	in.NetworkSettings.Networks = map[string]*network.EndpointSettings{"bridge": {NetworkID: "n0"}, "admin_net": {NetworkID: "n2"}}
	if spec = carryOver(in, img, false); len(spec.endpoints) != 1 || spec.primary {
		t.Errorf("default bridge: endpoints = %+v primary %v", spec.endpoints, spec.primary)
	}
}

func TestCarryOver_HostAndContainerNetwork(t *testing.T) {
	for _, mode := range []container.NetworkMode{"host", "none", "container:abc"} {
		in, img := inspectFixture(t, "docker")
		in.HostConfig.NetworkMode = mode
		in.Config.Hostname = "custom"
		spec := carryOver(in, img, false)
		if len(spec.endpoints) != 0 || spec.host.NetworkMode != mode {
			t.Errorf("%s: endpoints = %+v, mode %s", mode, spec.endpoints, spec.host.NetworkMode)
		}
		if got, want := spec.config.Hostname, map[bool]string{true: "custom", false: ""}[mode == "none"]; got != want {
			t.Errorf("%s: Hostname = %q, want %q", mode, got, want)
		}
		if published := len(spec.host.PortBindings) + len(spec.config.ExposedPorts); (published == 0) != mode.IsContainer() {
			t.Errorf("%s: %d ports", mode, published)
		}
	}
}

func TestCarryOver_GeneratedHostnameCleared(t *testing.T) {
	in, img := inspectFixture(t, "docker")
	if h := carryOver(in, img, false).config.Hostname; h != "" {
		t.Errorf("Hostname = %q, want cleared", h)
	}
	in.Config.Hostname = "web.example"
	if h := carryOver(in, img, false).config.Hostname; h != "web.example" {
		t.Errorf("Hostname = %q, want the user's", h)
	}
}

func TestCarryOver_PodmanGeneratedValuesDropped(t *testing.T) {
	in, img := inspectFixture(t, "podman")
	spec := carryOver(in, img, true)
	if !slices.Equal(spec.config.Env, []string{"APP=1"}) {
		t.Errorf("Env = %v, want only APP=1", spec.config.Env)
	}
	if spec.config.StopSignal != "" || spec.config.Hostname != "" {
		t.Errorf("StopSignal = %q, Hostname = %q", spec.config.StopSignal, spec.config.Hostname)
	}
	h := spec.host
	if h.CgroupParent != "" || h.Runtime != "" || h.MemorySwappiness != nil {
		t.Errorf("CgroupParent %q, Runtime %q, MemorySwappiness %v", h.CgroupParent, h.Runtime, h.MemorySwappiness)
	}
	if want := map[string]string{"team.example/note": "keep"}; !reflect.DeepEqual(h.Annotations, want) {
		t.Errorf("Annotations = %v, want %v", h.Annotations, want)
	}
	if len(h.Ulimits) != 1 || h.Ulimits[0].Name != "nofile" || h.Ulimits[0].Soft != 1024 || in.HostConfig.Ulimits[0].Name != "RLIMIT_NOFILE" {
		t.Errorf("Ulimits = %+v", h.Ulimits)
	}
	// NetworkMode says "bridge" although the container is on blog_net.
	if h.NetworkMode != "blog_net" || !spec.primary || len(spec.endpoints) != 1 || !slices.Equal(spec.endpoints[0].settings.Aliases, []string{"web1"}) {
		t.Errorf("NetworkMode %q, endpoints %+v", h.NetworkMode, spec.endpoints)
	}

	in.Config.User = "app"
	if env := carryOver(in, img, true).config.Env; !slices.Contains(env, "HOME=/root") {
		t.Errorf("Env = %v, want HOME kept when a user is set", env)
	}
}

func TestReadyWithin(t *testing.T) {
	cmd := []string{"CMD", "true"}
	for name, tc := range map[string]struct {
		h      *container.HealthConfig
		want   time.Duration
		health bool
	}{
		"none":         {nil, time.Minute, false},
		"disabled":     {&container.HealthConfig{Test: []string{"NONE"}}, time.Minute, false},
		"defaults":     {&container.HealthConfig{Test: cmd}, time.Minute, true},
		"fast":         {&container.HealthConfig{Test: cmd, Interval: time.Second, Timeout: time.Second}, time.Minute, true},
		"slow":         {&container.HealthConfig{Test: cmd, Interval: 90 * time.Second, Timeout: 10 * time.Second}, 100 * time.Second, true},
		"start period": {&container.HealthConfig{Test: cmd, StartPeriod: 2 * time.Minute}, 3 * time.Minute, true},
		"cap":          {&container.HealthConfig{Test: cmd, Interval: time.Hour}, 5 * time.Minute, true},
	} {
		if got, health := readyWithin(tc.h); got != tc.want || health != tc.health {
			t.Errorf("%s: %v %v, want %v %v", name, got, health, tc.want, tc.health)
		}
	}
}
