package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
)

// ErrImageNotFound means the engine has no image with that ID.
var ErrImageNotFound = errors.New("image not found")

// Container is one row of the Containers page.
type Container struct {
	ID             string
	Name           string    // Names[0] without the leading "/"
	Image          string    // display reference, see displayRef
	ImageID        string    // "sha256:…", as the engine reports it
	ImageExists    bool      // ImageID is among the local images
	State          string    // created|running|paused|restarting|removing|exited|dead
	Status         string    // engine text, e.g. "Up 3 days"
	Ports          []string  // published only: "0.0.0.0:80→80", "127.0.0.1:53→53/udp"; never nil
	ComposeProject string    // com.docker.compose.project label, "" if none
	Created        time.Time // UTC; zero when the engine didn't say
}

// ImageDetail is the image detail page's data.
type ImageDetail struct {
	ID         string     // "sha256:…"
	Tags       []ImageTag // never nil; empty when untagged
	Size       int64      // bytes
	Created    time.Time  // UTC; zero when the engine didn't say
	Containers []ContainerRef
}

// ContainerRef is a container using an image, for the image detail page.
type ContainerRef struct {
	ID, Name, State string
}

// composeProjectLabel is set by docker compose (and podman compose with the
// docker-compose provider) on every container of a project.
const composeProjectLabel = "com.docker.compose.project"

// ListContainers returns every container, running or not, sorted by name.
func (c *Client) ListContainers(ctx context.Context) ([]Container, error) {
	var out []Container
	err := c.do(ctx, func(ctx context.Context, api *client.Client) error {
		ctrs, err := api.ContainerList(ctx, client.ContainerListOptions{All: true})
		if err != nil {
			return err
		}
		imgs, err := api.ImageList(ctx, client.ImageListOptions{})
		if err != nil {
			return err
		}
		out = toContainers(ctrs.Items, imgs.Items)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ImageDetail returns one image and the containers (any state) whose image it is.
// id is the image's 64-character hex ID, without "sha256:".
func (c *Client) ImageDetail(ctx context.Context, id string) (ImageDetail, error) {
	var out ImageDetail
	err := c.do(ctx, func(ctx context.Context, api *client.Client) error {
		// "sha256:" keeps Podman from reading a bare 64-hex string as a
		// repository name (500 "invalid repository name") instead of a 404.
		img, err := api.ImageInspect(ctx, "sha256:"+id)
		if err != nil {
			return err
		}
		// Matched by ImageID rather than the ancestor filter: it counts the
		// same containers as the Images page (not those of child images), and
		// Podman's ancestor filter ignores "sha256:"-prefixed IDs.
		ctrs, err := api.ContainerList(ctx, client.ContainerListOptions{All: true})
		if err != nil {
			return err
		}
		out = toImageDetail(img.InspectResponse, ctrs.Items)
		return nil
	})
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return ImageDetail{}, fmt.Errorf("%w: %s", ErrImageNotFound, id)
		}
		return ImageDetail{}, err
	}
	return out, nil
}

func toContainers(ctrs []container.Summary, imgs []image.Summary) []Container {
	tags := make(map[string][]string, len(imgs))
	for _, s := range imgs {
		tags[s.ID] = append(tags[s.ID], s.RepoTags...)
	}
	out := make([]Container, 0, len(ctrs))
	for _, ct := range ctrs {
		imageID := ct.ImageID
		if _, known := tags[ct.Image]; imageID == "" && known { // very old Podman: no ImageID
			imageID = ct.Image
		}
		imageTags, exists := tags[imageID]
		c := Container{
			ID:             ct.ID,
			Name:           containerName(ct.Names, ct.ID),
			Image:          displayRef(ct.Image, imageID, imageTags),
			ImageID:        imageID,
			ImageExists:    exists && imageID != "",
			State:          containerState(string(ct.State)),
			Status:         ct.Status,
			Ports:          formatPorts(ct.Ports),
			ComposeProject: ct.Labels[composeProjectLabel],
		}
		if ct.Created > 0 {
			c.Created = time.Unix(ct.Created, 0).UTC()
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func toImageDetail(img image.InspectResponse, ctrs []container.Summary) ImageDetail {
	d := ImageDetail{ID: img.ID, Tags: []ImageTag{}, Size: img.Size, Containers: []ContainerRef{}}
	for _, ref := range img.RepoTags {
		if t, ok := parseRepoTag(ref); ok && !hasTag(d.Tags, t) {
			d.Tags = append(d.Tags, t)
		}
	}
	if t, err := time.Parse(time.RFC3339Nano, img.Created); err == nil && t.Unix() > 0 {
		d.Created = t.UTC()
	}
	for _, ct := range ctrs {
		if ct.ImageID != img.ID && (ct.ImageID != "" || ct.Image != img.ID) { // old Podman: ID in Image
			continue
		}
		d.Containers = append(d.Containers, ContainerRef{ID: ct.ID, Name: containerName(ct.Names, ct.ID), State: containerState(string(ct.State))})
	}
	sort.SliceStable(d.Containers, func(i, j int) bool { return d.Containers[i].Name < d.Containers[j].Name })
	return d
}

func containerName(names []string, id string) string {
	if len(names) > 0 {
		if n := strings.TrimPrefix(names[0], "/"); n != "" {
			return n
		}
	}
	return shortID(id)
}

// shortID is the 12-character form `docker ps` shows: "sha256:a875…" → "a8758716bb6a".
func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// displayRef is the repo:tag shown for a container's image. ref is the
// container's Image field: what it was created from, which may be a name,
// a digest reference or a bare image ID.
//
//   - Docker Hub prefixes Podman adds are stripped: "docker.io/library/nginx:1.25" → "nginx:1.25".
//   - A reference without a tag or digest gets ":latest": "nginx" → "nginx:latest".
//   - A digest reference ("postgres@sha256:…") is replaced by the image's
//     first tag, or shortened to "postgres@sha256:3a4264520e12" when it has none.
//   - A bare image ID ("sha256:…" or a hex prefix of imageID) is replaced by
//     the image's first tag, or its short ID when it has none.
func displayRef(ref, imageID string, tags []string) string {
	firstTag := func() (string, bool) {
		for _, t := range tags {
			if tag, ok := parseRepoTag(t); ok {
				return normalizeRef(tag.Repository + ":" + tag.Tag), true
			}
		}
		return "", false
	}
	switch {
	case ref == "" || isImageID(ref, imageID):
		if t, ok := firstTag(); ok {
			return t
		}
		if imageID != "" {
			return shortID(imageID)
		}
		return shortID(ref)
	case strings.Contains(ref, "@"):
		if t, ok := firstTag(); ok {
			return t
		}
		repo, digest, _ := strings.Cut(normalizeRef(ref), "@")
		algo, hex, ok := strings.Cut(digest, ":")
		if ok && len(hex) > 12 {
			hex = hex[:12]
		}
		if !ok {
			return repo + "@" + digest
		}
		return repo + "@" + algo + ":" + hex
	}
	return normalizeRef(ref)
}

func normalizeRef(ref string) string {
	if r, ok := strings.CutPrefix(ref, "docker.io/library/"); ok {
		ref = r
	} else if r, ok := strings.CutPrefix(ref, "docker.io/"); ok {
		ref = r
	}
	if strings.Contains(ref, "@") {
		return ref
	}
	if _, ok := parseRepoTag(ref); !ok {
		return ref + ":latest"
	}
	return ref
}

func isImageID(ref, imageID string) bool {
	if strings.HasPrefix(ref, "sha256:") {
		return true
	}
	hex := strings.TrimPrefix(imageID, "sha256:")
	if len(ref) < 4 || !strings.HasPrefix(hex, ref) {
		return false
	}
	for _, r := range ref {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// formatPorts lists published ports as "ip:public→private", with "/udp" (or
// another non-tcp protocol) appended. Unpublished ports are left out, an
// unset IP is shown as 0.0.0.0, IPv6 addresses are bracketed, and the [::]
// twin Docker adds next to every 0.0.0.0 binding is dropped. Sorted by
// private port, then public port. Never nil.
func formatPorts(ports []container.PortSummary) []string {
	type key struct {
		pub, priv uint16
		proto     string
	}
	published := make([]container.PortSummary, 0, len(ports))
	wildcard4 := map[key]bool{}
	for _, p := range ports {
		if p.PublicPort == 0 {
			continue
		}
		published = append(published, p)
		if !p.IP.IsValid() || (p.IP.Is4() && p.IP.IsUnspecified()) {
			wildcard4[key{p.PublicPort, p.PrivatePort, p.Type}] = true
		}
	}
	sort.SliceStable(published, func(i, j int) bool {
		a, b := published[i], published[j]
		if a.PrivatePort != b.PrivatePort {
			return a.PrivatePort < b.PrivatePort
		}
		return a.PublicPort < b.PublicPort
	})
	out := make([]string, 0, len(published))
	seen := map[string]bool{}
	for _, p := range published {
		if p.IP.Is6() && p.IP.IsUnspecified() && wildcard4[key{p.PublicPort, p.PrivatePort, p.Type}] {
			continue
		}
		ip := "0.0.0.0"
		switch {
		case p.IP.Is6():
			ip = "[" + p.IP.String() + "]"
		case p.IP.IsValid():
			ip = p.IP.String()
		}
		s := fmt.Sprintf("%s:%d→%d", ip, p.PublicPort, p.PrivatePort)
		if p.Type != "" && p.Type != "tcp" {
			s += "/" + p.Type
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// containerState maps the states only Podman reports to Docker's, so callers
// see one set. Docker also says "running" until a stopping container is down.
func containerState(s string) string {
	switch s {
	case "stopping":
		return "running"
	case "stopped":
		return "exited"
	case "configured", "initialized":
		return "created"
	case "unknown", "bad":
		return "dead"
	}
	return s
}
