package engine

import (
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

// Readiness limits of an upgraded container (design #21).
const (
	minReadyWithin = 60 * time.Second
	maxReadyWithin = 5 * time.Minute
	// defaultHealthDuration is the engines' default interval and timeout.
	defaultHealthDuration = 30 * time.Second
	defaultHealthRetries  = 3
)

// podSandboxAnnotation holds the pod id of a Podman container in a pod.
const podSandboxAnnotation = "io.kubernetes.cri-o.SandboxID"

// generatedAnnotations are the prefixes of annotations Podman writes itself.
var generatedAnnotations = []string{
	"io.container.manager", "io.kubernetes.cri-o.", "org.opencontainers.image.", "org.systemd.property.",
}

// endpoint is one network the new container joins.
type endpoint struct {
	network  string
	settings *network.EndpointSettings
}

// emptyImageConfig returns a config that sets nothing, for an image that
// reports none. (Generic, so the image-spec module stays an indirect one.)
func emptyImageConfig[T any](*T) *T { return new(T) }

// createSpec is everything ContainerCreate needs except image and name.
type createSpec struct {
	config    *container.Config
	host      *container.HostConfig
	endpoints []endpoint
	// primary: endpoints[0] goes into the create request. When false (the
	// container's main network is the default bridge) all are connected later.
	primary bool
}

// carryOver turns an inspected container and the image it runs into the
// request that recreates it on another image. The engine reports the user's
// settings merged with the image's defaults; whatever equals the old image's
// value is left out, so the new image's default applies.
func carryOver(in container.InspectResponse, from image.InspectResponse, podman bool) createSpec {
	if from.Config == nil {
		from.Config = emptyImageConfig(from.Config)
	}
	img := from.Config
	cfg, host := *in.Config, *in.HostConfig
	mode := host.NetworkMode

	cfg.Image = ""
	cfg.OnBuild = nil
	cfg.Env = carryEnv(cfg.Env, img.Env, podman, cfg.User)
	cfg.Labels = carryMap(cfg.Labels, img.Labels)
	if slices.Equal(cfg.Entrypoint, img.Entrypoint) {
		cfg.Entrypoint = nil
		if slices.Equal(cfg.Cmd, img.Cmd) {
			cfg.Cmd = nil
		}
	} // else keep both: setting an entrypoint clears the image's command
	if cfg.User == img.User {
		cfg.User = ""
	}
	if workingDir(cfg.WorkingDir) == workingDir(img.WorkingDir) {
		cfg.WorkingDir = ""
	}
	if signalNumber(cfg.StopSignal) == signalNumber(img.StopSignal) {
		cfg.StopSignal = ""
	}
	if sameHealthcheck(cfg.Healthcheck, img.Healthcheck) {
		cfg.Healthcheck = nil
	}
	if slices.Equal(cfg.Shell, img.Shell) {
		cfg.Shell = nil
	}

	ports := network.PortSet{}
	for p := range cfg.ExposedPorts {
		_, fromImage := img.ExposedPorts[p.String()]
		_, published := host.PortBindings[p]
		if !fromImage || published {
			ports[p] = struct{}{}
		}
	}
	cfg.ExposedPorts = ports

	var covered map[string]bool
	host.Mounts, covered = carryMounts(in)
	volumes := map[string]struct{}{}
	for dest := range cfg.Volumes {
		if _, fromImage := img.Volumes[dest]; !fromImage && !covered[path.Clean(dest)] {
			volumes[dest] = struct{}{}
		}
	}
	cfg.Volumes = volumes

	if cfg.Hostname == shortID(in.ID) || mode.IsHost() || mode.IsContainer() || host.UTSMode.IsHost() {
		cfg.Hostname, cfg.Domainname = "", ""
	}
	if mode.IsContainer() {
		cfg.ExposedPorts, host.PortBindings, host.PublishAllPorts = nil, nil, false
	}
	host.ContainerIDFile = ""
	if podman {
		dropPodmanGenerated(&host)
	}
	spec := createSpec{config: &cfg, host: &host}
	spec.endpoints, spec.primary = carryEndpoints(in, spec.host, podman)
	return spec
}

func carryEnv(env, image []string, podman bool, user string) []string {
	defaults := make(map[string]bool, len(image))
	for _, kv := range image {
		defaults[kv] = true
	}
	out := []string{}
	for _, kv := range env {
		if defaults[kv] {
			continue
		}
		key, value, _ := strings.Cut(kv, "=")
		if podman && (key == "container" || key == "HOSTNAME" ||
			(key == "HOME" && value == "/root" && (user == "" || user == "root" || user == "0"))) {
			continue // Podman adds these to every container
		}
		out = append(out, kv)
	}
	return out
}

func carryMap(m, image map[string]string) map[string]string {
	out := maps.Clone(m)
	maps.DeleteFunc(out, func(k, v string) bool {
		def, ok := image[k]
		return ok && def == v
	})
	return out
}

func workingDir(d string) string {
	if d == "" {
		return "/"
	}
	return path.Clean(d)
}

// signalNumbers covers the signals images use to stop; Podman reports them
// as numbers.
var signalNumbers = map[string]string{
	"": "15", "HUP": "1", "INT": "2", "QUIT": "3", "KILL": "9", "USR1": "10", "USR2": "12", "TERM": "15", "WINCH": "28", "PWR": "30",
}

func signalNumber(s string) string {
	s = strings.TrimPrefix(strings.ToUpper(s), "SIG")
	if n, ok := signalNumbers[s]; ok {
		return n
	}
	return s
}

func normalHealthcheck(h *container.HealthConfig) container.HealthConfig {
	if h == nil || len(h.Test) == 0 {
		return container.HealthConfig{}
	}
	out := *h
	if out.Interval == 0 {
		out.Interval = defaultHealthDuration
	}
	if out.Timeout == 0 {
		out.Timeout = defaultHealthDuration
	}
	if out.Retries == 0 {
		out.Retries = defaultHealthRetries
	}
	return out
}

func sameHealthcheck(a, b *container.HealthConfig) bool {
	x, y := normalHealthcheck(a), normalHealthcheck(b)
	return slices.Equal(x.Test, y.Test) && x.Interval == y.Interval && x.Timeout == y.Timeout &&
		x.StartPeriod == y.StartPeriod && x.StartInterval == y.StartInterval && x.Retries == y.Retries
}

// readyWithin is how long a container with healthcheck h may take to become
// ready, and whether it has one. The limit is 60 s, or as long as the check
// needs for its first result, up to 5 minutes.
func readyWithin(h *container.HealthConfig) (time.Duration, bool) {
	n := normalHealthcheck(h)
	if len(n.Test) == 0 || n.Test[0] == "NONE" {
		return minReadyWithin, false
	}
	return min(max(minReadyWithin, n.StartPeriod+n.Interval+n.Timeout), maxReadyWithin), true
}

// carryMounts returns HostConfig.Mounts with every volume named, plus one
// entry for each volume only the inspected Mounts list: anonymous volumes
// (docker run -v /data, an image's VOLUME). They are attached by name, so
// the data moves along. covered holds every destination that is taken care
// of, by a bind or a mount.
func carryMounts(in container.InspectResponse) (mounts []mount.Mount, covered map[string]bool) {
	names := map[string]container.MountPoint{}
	for _, m := range in.Mounts {
		if m.Type == mount.TypeVolume && m.Name != "" {
			names[path.Clean(m.Destination)] = m
		}
	}
	covered = map[string]bool{}
	for _, b := range in.HostConfig.Binds {
		if parts := strings.Split(b, ":"); len(parts) >= 2 {
			covered[path.Clean(parts[1])] = true
		}
	}
	for _, m := range in.HostConfig.Mounts {
		dest := path.Clean(m.Target)
		if v, ok := names[dest]; ok && m.Type == mount.TypeVolume && m.Source == "" {
			m.Source = v.Name
		}
		covered[dest] = true
		mounts = append(mounts, m)
	}
	for _, m := range in.Mounts { // in.Mounts keeps the engine's order
		dest := path.Clean(m.Destination)
		if v, ok := names[dest]; ok && !covered[dest] {
			covered[dest] = true
			mounts = append(mounts, mount.Mount{Type: mount.TypeVolume, Source: v.Name, Target: m.Destination, ReadOnly: !m.RW})
		}
	}
	return mounts, covered
}

// dropPodmanGenerated clears host settings Podman's inspect reports for
// every container although nobody set them.
func dropPodmanGenerated(host *container.HostConfig) {
	if strings.Contains(host.CgroupParent, "libpod_pod_") {
		host.CgroupParent = ""
	}
	if host.Runtime == "oci" {
		host.Runtime = ""
	}
	if host.MemorySwappiness != nil && *host.MemorySwappiness == 0 {
		host.MemorySwappiness = nil // "not set" is reported as 0
	}
	host.Annotations = maps.Clone(host.Annotations)
	maps.DeleteFunc(host.Annotations, func(k, _ string) bool {
		return slices.ContainsFunc(generatedAnnotations, func(p string) bool { return strings.HasPrefix(k, p) })
	})
	limits := make([]*container.Ulimit, 0, len(host.Ulimits))
	for _, u := range host.Ulimits {
		l := *u
		l.Name = strings.ToLower(strings.TrimPrefix(l.Name, "RLIMIT_"))
		limits = append(limits, &l)
	}
	host.Ulimits = limits
}

// carryEndpoints lists the networks to join besides the default bridge,
// which needs no endpoint. primary reports that the first one is the
// container's main network. On Podman NetworkMode says "bridge" even on a
// user network, so host.NetworkMode is then set to the first network.
func carryEndpoints(in container.InspectResponse, host *container.HostConfig, podman bool) (out []endpoint, primary bool) {
	mode := host.NetworkMode
	if mode.IsHost() || mode.IsNone() || mode.IsContainer() || in.NetworkSettings == nil {
		return nil, false
	}
	onDefault := false
	for _, name := range slices.Sorted(maps.Keys(in.NetworkSettings.Networks)) {
		ep := in.NetworkSettings.Networks[name]
		switch {
		case name == network.NetworkBridge, podman && name == podmanDefaultNetwork:
			onDefault = true
			continue
		case ep == nil:
			ep = &network.EndpointSettings{}
		case podman && ep.NetworkID == "": // "pasta", "slirp4netns": not a network
			continue
		}
		out = append(out, endpoint{network: name, settings: &network.EndpointSettings{
			IPAMConfig: ep.IPAMConfig.Copy(), Links: slices.Clone(ep.Links), DriverOpts: maps.Clone(ep.DriverOpts), GwPriority: ep.GwPriority,
			Aliases: slices.DeleteFunc(slices.Clone(ep.Aliases), func(a string) bool { return a == shortID(in.ID) }),
		}})
	}
	if len(out) == 0 {
		return nil, false
	}
	if podman && mode.IsBridge() && !onDefault {
		host.NetworkMode = container.NetworkMode(out[0].network)
		return out, true
	}
	for i, e := range out {
		ep := in.NetworkSettings.Networks[e.network]
		if e.network == string(mode) || (ep != nil && ep.NetworkID != "" && ep.NetworkID == string(mode)) {
			out[0], out[i] = out[i], out[0]
			return out, true
		}
	}
	return out, false
}

// podmanDefaultNetwork is what Podman calls its default bridge.
const podmanDefaultNetwork = "podman"
