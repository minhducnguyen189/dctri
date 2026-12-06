package engine

import (
	"context"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
)

// ImageTag is one repository:tag reference of an image.
type ImageTag struct {
	Repository string // "nginx", "ghcr.io/home-assistant/home-assistant", "localhost:5000/app"
	Tag        string // "1.25.3"
}

// Image is a top-level image on the host (what `docker images` lists).
type Image struct {
	ID         string     // full content ID, "sha256:…"
	Tags       []ImageTag // empty: untagged (dangling)
	Size       int64      // bytes
	Created    time.Time  // UTC; zero when the engine didn't say
	Containers int        // containers in any state whose image is ID
}

// ListTimeout bounds one ListImages call (two engine requests).
const ListTimeout = 10 * time.Second

// ListImages returns the top-level images with the number of containers
// (running or stopped) using each one. The engine's own count is not used:
// Docker reports -1 from /images/json unless asked for disk usage.
func (c *Client) ListImages(ctx context.Context) ([]Image, error) {
	timeout := c.listTimeout
	if timeout == 0 {
		timeout = ListTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	api, fresh, err := c.conn(ctx)
	if err != nil {
		return nil, err
	}
	images, err := listImages(ctx, api)
	if err != nil {
		err = c.fail(api, err)
		if fresh || ctx.Err() != nil || !isUnavailable(err) {
			return nil, err
		}
		// The cached connection went stale (engine restarted or replaced):
		// detect again once before giving up.
		if api, _, err = c.conn(ctx); err != nil {
			return nil, err
		}
		if images, err = listImages(ctx, api); err != nil {
			return nil, c.fail(api, err)
		}
	}
	return images, nil
}

func listImages(ctx context.Context, api *client.Client) ([]Image, error) {
	imgs, err := api.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, err
	}
	ctrs, err := api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, err
	}
	return toImages(imgs.Items, ctrs.Items), nil
}

// toImages turns SDK summaries into Images, counting containers per image ID.
func toImages(imgs []image.Summary, ctrs []container.Summary) []Image {
	known := make(map[string]bool, len(imgs))
	for _, s := range imgs {
		known[s.ID] = true
	}
	counts := make(map[string]int, len(imgs))
	for _, ct := range ctrs {
		id := ct.ImageID
		if id == "" && known[ct.Image] { // very old Podman: no ImageID, Image holds the ID
			id = ct.Image
		}
		if id != "" {
			counts[id]++
		}
	}

	out := make([]Image, 0, len(imgs))
	index := make(map[string]int, len(imgs))
	for _, s := range imgs {
		i, seen := index[s.ID]
		if !seen {
			img := Image{ID: s.ID, Tags: []ImageTag{}, Size: s.Size, Containers: counts[s.ID]}
			if s.Created > 0 {
				img.Created = time.Unix(s.Created, 0).UTC()
			}
			out = append(out, img)
			i = len(out) - 1
			index[s.ID] = i
		}
		for _, ref := range s.RepoTags {
			tag, ok := parseRepoTag(ref)
			if ok && !hasTag(out[i].Tags, tag) {
				out[i].Tags = append(out[i].Tags, tag)
			}
		}
	}
	return out
}

// parseRepoTag splits "repo:tag" at the last ':' after the last '/', so a
// registry port stays in the repository. "<none>:<none>", "" and references
// without a tag report ok=false.
func parseRepoTag(ref string) (ImageTag, bool) {
	if ref == "" || ref == "<none>:<none>" {
		return ImageTag{}, false
	}
	i := strings.LastIndex(ref, ":")
	if i <= strings.LastIndex(ref, "/") || i == len(ref)-1 || i == 0 {
		return ImageTag{}, false
	}
	t := ImageTag{Repository: ref[:i], Tag: ref[i+1:]}
	if t.Repository == "<none>" || t.Tag == "<none>" {
		return ImageTag{}, false
	}
	return t, true
}

func hasTag(tags []ImageTag, t ImageTag) bool {
	for _, x := range tags {
		if x == t {
			return true
		}
	}
	return false
}
