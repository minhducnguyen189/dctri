package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/minhducnguyen189/dctri/internal/natural"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// OldSuffix is appended to the name of a container while it is replaced.
const OldSuffix = "-dctri-old"

// maxLogTail caps what ContainerLogTail returns, in bytes.
const maxLogTail = 16 << 10

// Codes of a BlockedError.
const (
	BlockedAutoRemove    = "auto_remove"
	BlockedSwarm         = "swarm"
	BlockedSystemd       = "systemd"
	BlockedPodNetwork    = "pod_network"
	BlockedSharedNetwork = "shared_network" // Detail: the container using this one's network
	BlockedOldExists     = "old_exists"     // Detail: the leftover container's name
	BlockedImageMissing  = "image_missing"
)

var (
	// ErrNotRunning means an upgrade was refused because the container isn't running.
	ErrNotRunning = errors.New("container is not running")
	// ErrImageChanged means a ref no longer names the image the user chose.
	ErrImageChanged = errors.New("image changed")
)

// BlockedError is why a container can't be upgraded at all.
type BlockedError struct{ Code, Detail string }

func (e *BlockedError) Error() string {
	if e.Detail == "" {
		return "upgrade blocked: " + e.Code
	}
	return "upgrade blocked: " + e.Code + " (" + e.Detail + ")"
}

// UpgradeSource is a container as the Upgrade dialog needs it.
type UpgradeSource struct {
	Container      ContainerRef
	ConfigRef      string // what it was created from: "nginx:1.25.3", "postgres@sha256:…"
	Label          string // ConfigRef as displayed
	Repository     string // "" when it can't be told (a bare image ID with no tag)
	ImageID        string
	ImageExists    bool // the image is still on the host
	ImageCreated   time.Time
	ComposeProject string
	InPod          bool
	PodName        string          // "" when unknown
	Blocked        *BlockedError   // nil when it can be upgraded
	Options        []UpgradeOption // never nil; empty when Blocked
}

// UpgradeOption is another build of the container's repository on the host.
type UpgradeOption struct {
	Ref, Label, Tag, ImageID string
	Created                  time.Time
	Older                    bool          // built before the current image
	SameTag                  bool          // the ref the container already uses
	ReadyWithin              time.Duration // how long the new container may take
	HasHealth                bool
}

// UpgradePlan is everything needed to recreate a container on another image.
type UpgradePlan struct {
	Source  UpgradeSource
	Target  UpgradeOption
	OldName string // "web-dctri-old"

	spec createSpec
}

// ContainerProbe is a container's state while an upgrade watches it.
type ContainerProbe struct {
	ID, Name, ImageID, State string
	ExitCode, RestartCount   int
	Health                   string // "", starting, healthy, unhealthy
}

// ShortRef is ref as dctri shows it: without Docker Hub prefixes, and with
// ":latest" when it has no tag or digest.
func ShortRef(ref string) string { return normalizeRef(ref) }

// UpgradeSource describes the running container id, whether it can be
// upgraded, and the images it can move to. Errors as the container actions,
// plus ErrNotRunning; Container is set whenever the container was found.
func (c *Client) UpgradeSource(ctx context.Context, id string) (UpgradeSource, error) {
	src, _, err := c.upgradeSource(ctx, id)
	return src, err
}

// PlanUpgrade checks again that id can be upgraded to ref, which must still
// name imageID, and prepares the new container. It changes nothing. A
// refusal is a *BlockedError or ErrImageChanged; the plan returned with an
// error only has its Source set.
func (c *Client) PlanUpgrade(ctx context.Context, id, ref, imageID string) (*UpgradePlan, error) {
	src, spec, err := c.upgradeSource(ctx, id)
	plan := &UpgradePlan{Source: src, OldName: src.Container.Name + OldSuffix, spec: spec}
	if err != nil {
		return plan, err
	}
	if src.Blocked != nil {
		return plan, src.Blocked
	}
	i := slices.IndexFunc(src.Options, func(o UpgradeOption) bool { return o.Ref == ref && o.ImageID == imageID })
	if i < 0 {
		return plan, fmt.Errorf("%w: %s", ErrImageChanged, ref)
	}
	plan.Target = src.Options[i]
	return plan, nil
}

func (c *Client) upgradeSource(ctx context.Context, id string) (UpgradeSource, createSpec, error) {
	src := UpgradeSource{Options: []UpgradeOption{}}
	var spec createSpec
	info, err := c.Info(ctx)
	if err != nil {
		return src, spec, err
	}
	podman := info.Kind == Podman
	err = c.runAction(ctx, func(ctx context.Context, api *client.Client) error {
		res, err := api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			return err
		}
		in := res.Container
		src = UpgradeSource{Container: inspectedRef(in), ImageID: fullImageID(in.Image), Options: []UpgradeOption{}}
		if src.Container.State != string(container.StateRunning) {
			return ErrNotRunning
		}
		if in.Config == nil || in.HostConfig == nil {
			return errors.New("the engine returned no configuration for this container")
		}

		img, err := api.ImageInspect(ctx, src.ImageID)
		if err != nil && !cerrdefs.IsNotFound(err) {
			return err
		}
		src.ImageExists = err == nil
		describeSource(&src, in, img.InspectResponse)

		ctrs, err := api.ContainerList(ctx, client.ContainerListOptions{All: true})
		if err != nil {
			return err
		}
		if src.Blocked, err = blockedBy(ctx, api, src, in, ctrs.Items); err != nil || src.Blocked != nil {
			return err
		}
		spec = carryOver(in, img.InspectResponse, podman)
		if src.Repository != "" {
			src.Options, err = upgradeOptions(ctx, api, src, spec)
		}
		return err
	})
	return src, spec, err
}

func inspectedRef(in container.InspectResponse) ContainerRef {
	ref := ContainerRef{ID: in.ID, Name: strings.TrimPrefix(in.Name, "/")}
	if in.State != nil {
		ref.State = string(in.State.Status)
	}
	if ref.Name == "" {
		ref.Name = shortID(in.ID)
	}
	return ref
}

func fullImageID(id string) string {
	if id == "" || strings.HasPrefix(id, "sha256:") {
		return id
	}
	return "sha256:" + id
}

func imageCreated(img image.InspectResponse) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, img.Created); err == nil && t.Unix() > 0 {
		return t.UTC()
	}
	return time.Time{}
}

// describeSource fills what the dialog shows about the container and its image.
func describeSource(src *UpgradeSource, in container.InspectResponse, img image.InspectResponse) {
	src.ConfigRef = in.Config.Image
	src.Label = displayRef(src.ConfigRef, src.ImageID, img.RepoTags)
	src.ImageCreated = imageCreated(img)
	src.ComposeProject = in.Config.Labels[composeProjectLabel]
	if in.HostConfig.Annotations[podSandboxAnnotation] != "" {
		src.InPod, src.PodName = true, src.ComposeProject
	}

	ref := normalizeRef(src.ConfigRef)
	if ref == ":latest" || isImageID(src.ConfigRef, src.ImageID) {
		ref = src.Label // the image's first tag, or a short ID
	}
	if repo, _, ok := strings.Cut(ref, "@"); ok {
		src.Repository = normalRepository(repo)
	} else if t, ok := parseRepoTag(ref); ok {
		src.Repository = t.Repository
	}
}

// normalRepository drops the tag of "repo:tag@sha256:…".
func normalRepository(repo string) string {
	if t, ok := parseRepoTag(repo); ok {
		return t.Repository
	}
	return repo
}

// blockedBy applies the design's refusals in order.
func blockedBy(ctx context.Context, api *client.Client, src UpgradeSource, in container.InspectResponse, ctrs []container.Summary) (*BlockedError, error) {
	unit := in.Config.Labels["PODMAN_SYSTEMD_UNIT"]
	switch {
	case in.HostConfig.AutoRemove:
		return &BlockedError{Code: BlockedAutoRemove}, nil
	case in.Config.Labels["com.docker.swarm.service.name"] != "":
		return &BlockedError{Code: BlockedSwarm}, nil
	case unit != "" && !strings.HasPrefix(unit, "podman-compose@"):
		return &BlockedError{Code: BlockedSystemd}, nil
	case src.InPod && in.HostConfig.NetworkMode.IsContainer():
		return &BlockedError{Code: BlockedPodNetwork}, nil
	}
	for _, ct := range ctrs {
		if ct.ID == in.ID {
			continue
		}
		mode := container.NetworkMode(ct.HostConfig.NetworkMode)
		if mode == "" { // Podman's list has no HostConfig
			other, err := api.ContainerInspect(ctx, ct.ID, client.ContainerInspectOptions{})
			if cerrdefs.IsNotFound(err) {
				continue // removed since it was listed
			}
			if err != nil {
				return nil, err
			}
			if other.Container.HostConfig != nil {
				mode = other.Container.HostConfig.NetworkMode
			}
		}
		if target, ok := strings.CutPrefix(string(mode), "container:"); ok && namesContainer(target, src.Container) {
			return &BlockedError{Code: BlockedSharedNetwork, Detail: containerName(ct.Names, ct.ID)}, nil
		}
	}
	oldName := src.Container.Name + OldSuffix
	for _, ct := range ctrs {
		if slices.Contains(ct.Names, "/"+oldName) || slices.Contains(ct.Names, oldName) {
			return &BlockedError{Code: BlockedOldExists, Detail: oldName}, nil
		}
	}
	if !src.ImageExists {
		return &BlockedError{Code: BlockedImageMissing}, nil
	}
	return nil, nil
}

// namesContainer reports whether target (an ID, an ID prefix or a name) is ct.
func namesContainer(target string, ct ContainerRef) bool {
	return strings.TrimPrefix(target, "/") == ct.Name || (len(target) >= 12 && strings.HasPrefix(ct.ID, target))
}

// upgradeOptions lists every local tag of the repository with another image,
// newest build first.
func upgradeOptions(ctx context.Context, api *client.Client, src UpgradeSource, spec createSpec) ([]UpgradeOption, error) {
	imgs, err := api.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, err
	}
	out := []UpgradeOption{}
	for _, s := range imgs.Items {
		if fullImageID(s.ID) == src.ImageID {
			continue
		}
		var refs []string
		for _, ref := range s.RepoTags {
			if t, ok := parseRepoTag(ref); ok && normalizeRef(ref) == src.Repository+":"+t.Tag && !slices.Contains(refs, ref) {
				refs = append(refs, ref)
			}
		}
		if len(refs) == 0 {
			continue
		}
		img, err := api.ImageInspect(ctx, s.ID)
		if cerrdefs.IsNotFound(err) {
			continue // removed since it was listed
		}
		if err != nil {
			return nil, err
		}
		health := spec.config.Healthcheck
		if health == nil && img.Config != nil {
			health = img.Config.Healthcheck
		}
		within, hasHealth := readyWithin(health)
		created := imageCreated(img.InspectResponse)
		for _, ref := range refs {
			t, _ := parseRepoTag(ref)
			label := normalizeRef(ref)
			out = append(out, UpgradeOption{
				Ref: ref, Label: label, Tag: t.Tag, ImageID: fullImageID(s.ID), Created: created,
				Older:       !created.IsZero() && created.Before(src.ImageCreated),
				SameTag:     label == normalizeRef(src.ConfigRef),
				ReadyWithin: within, HasHealth: hasHealth,
			})
		}
	}
	slices.SortStableFunc(out, func(a, b UpgradeOption) int {
		if c := b.Created.Compare(a.Created); c != 0 {
			return c
		}
		switch {
		case natural.Less(b.Tag, a.Tag):
			return -1
		case natural.Less(a.Tag, b.Tag):
			return 1
		}
		return 0
	})
	return out, nil
}

// CreateFromPlan creates (but doesn't start) the replacement under the
// original name, which must be free, and joins its networks. When a network
// can't be joined it returns the id together with the error.
func (c *Client) CreateFromPlan(ctx context.Context, p *UpgradePlan) (string, error) {
	var id string
	err := c.runAction(ctx, func(ctx context.Context, api *client.Client) error {
		opts := client.ContainerCreateOptions{
			Name: p.Source.Container.Name, Image: p.Target.Ref, Config: p.spec.config, HostConfig: p.spec.host,
		}
		later := p.spec.endpoints
		if p.spec.primary {
			// One network per create: several need Docker API 1.44.
			opts.NetworkingConfig = &network.NetworkingConfig{
				EndpointsConfig: map[string]*network.EndpointSettings{later[0].network: later[0].settings},
			}
			later = later[1:]
		}
		res, err := api.ContainerCreate(ctx, opts)
		if err != nil {
			return err
		}
		id = res.ID
		for _, e := range later {
			if _, err := api.NetworkConnect(ctx, e.network, client.NetworkConnectOptions{Container: id, EndpointConfig: e.settings}); err != nil {
				return &ActionError{Message: fmt.Sprintf("network %s: %s", e.network, strings.TrimPrefix(err.Error(), daemonPrefix))}
			}
		}
		return nil
	})
	return id, err
}

// RenameContainer renames a container.
func (c *Client) RenameContainer(ctx context.Context, id, name string) error {
	return c.runAction(ctx, func(ctx context.Context, api *client.Client) error {
		_, err := api.ContainerRename(ctx, id, client.ContainerRenameOptions{NewName: name})
		return err
	})
}

// ProbeContainer returns the container's current state, or ErrContainerNotFound.
func (c *Client) ProbeContainer(ctx context.Context, idOrName string) (ContainerProbe, error) {
	var p ContainerProbe
	err := c.do(ctx, func(ctx context.Context, api *client.Client) error {
		res, err := api.ContainerInspect(ctx, idOrName, client.ContainerInspectOptions{})
		if err != nil {
			return err
		}
		in := res.Container
		ref := inspectedRef(in)
		p = ContainerProbe{ID: ref.ID, Name: ref.Name, State: ref.State, ImageID: fullImageID(in.Image), RestartCount: in.RestartCount}
		if in.State != nil {
			p.ExitCode = in.State.ExitCode
			if h := in.State.Health; h != nil && h.Status != container.NoHealthcheck {
				p.Health = string(h.Status)
			}
		}
		return nil
	})
	return p, actionErr(ctx, err, 0, false)
}

// ContainerLogTail returns the last lines of a container's output, both
// streams together, at most 16 KiB.
func (c *Client) ContainerLogTail(ctx context.Context, id string, lines int) (string, error) {
	var out string
	err := c.do(ctx, func(ctx context.Context, api *client.Client) error {
		res, err := api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			return err
		}
		logs, err := api.ContainerLogs(ctx, id, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Tail: strconv.Itoa(lines)})
		if err != nil {
			return err
		}
		defer logs.Close()
		tail := &tailWriter{max: maxLogTail}
		if cfg := res.Container.Config; cfg != nil && cfg.Tty {
			_, err = io.Copy(tail, logs)
		} else {
			_, err = stdcopy.StdCopy(tail, tail, logs)
		}
		out = tail.lastLines(lines)
		return err
	})
	return out, actionErr(ctx, err, 0, false)
}

// tailWriter keeps the last max bytes written to it.
type tailWriter struct {
	max int
	buf []byte
}

func (w *tailWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	if extra := len(w.buf) - w.max; extra > 0 {
		w.buf = append(w.buf[:0], w.buf[extra:]...)
	}
	return len(p), nil
}

func (w *tailWriter) lastLines(n int) string {
	b := w.buf
	for len(b) > 0 && !utf8.RuneStart(b[0]) { // cut in the middle of a character
		b = b[1:]
	}
	// Invalid bytes are dropped, not replaced, so the text can't grow past max.
	s := strings.ToValidUTF8(strings.ReplaceAll(string(b), "\r\n", "\n"), "")
	all := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return strings.Join(all[max(0, len(all)-n):], "\n")
}

// ForceRemoveContainer removes a container in any state. It never removes volumes.
func (c *Client) ForceRemoveContainer(ctx context.Context, id string) error {
	return c.runAction(ctx, func(ctx context.Context, api *client.Client) error {
		_, err := api.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true})
		return err
	})
}

// runAction runs fn within ActionTimeout and maps its error like act does.
func (c *Client) runAction(ctx context.Context, fn func(context.Context, *client.Client) error) error {
	timeout := c.actionTimeout
	if timeout == 0 {
		timeout = ActionTimeout
	}
	start := time.Now()
	err := c.doWithin(ctx, timeout, fn)
	return actionErr(ctx, err, timeout, time.Since(start) >= timeout)
}
