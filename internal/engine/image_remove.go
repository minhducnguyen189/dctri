package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
)

// PruneTimeout bounds one prune: a host can hold hundreds of old builds.
const PruneTimeout = 10 * time.Minute

// ErrImageInUse means a remove was refused because a container, running or
// not, uses the image.
var ErrImageInUse = errors.New("image is used by a container")

// PruneResult is what PruneImages removed.
type PruneResult struct {
	Removed   int   // images that were listed before and are gone now
	Reclaimed int64 // bytes, as the engine reports them
}

// RemoveImage removes the image with the 64-character hex ID and all its
// names, never by force. An image a container uses is refused before
// anything is untagged.
func (c *Client) RemoveImage(ctx context.Context, id string) error {
	err := c.runAction(ctx, func(ctx context.Context, api *client.Client) error {
		full := "sha256:" + id
		img, err := api.ImageInspect(ctx, full)
		if err != nil {
			return err
		}
		ctrs, err := api.ContainerList(ctx, client.ContainerListOptions{All: true})
		if err != nil {
			return err
		}
		if usedBy(ctrs.Items, full) {
			return ErrImageInUse
		}
		// Both engines refuse to remove an image by ID while it has several
		// names, so all but the last go first.
		names := realNames(img.RepoTags)
		for i := 0; i < len(names)-1; i++ {
			if _, err := api.ImageRemove(ctx, names[i], client.ImageRemoveOptions{PruneChildren: true}); err != nil {
				return err
			}
		}
		_, err = api.ImageRemove(ctx, full, client.ImageRemoveOptions{PruneChildren: true})
		return err
	})
	if errors.Is(err, ErrContainerNotFound) { // runAction's word for the engine's 404
		return fmt.Errorf("%w: %s", ErrImageNotFound, id)
	}
	return err
}

// PruneImages is `docker image prune` / `podman image prune`: the engine
// removes every untagged image no container uses.
func (c *Client) PruneImages(ctx context.Context) (PruneResult, error) {
	var out PruneResult
	start := time.Now()
	err := c.doWithin(ctx, PruneTimeout, func(ctx context.Context, api *client.Client) error {
		before, err := api.ImageList(ctx, client.ImageListOptions{})
		if err != nil {
			return err
		}
		res, err := api.ImagePrune(ctx, client.ImagePruneOptions{Filters: make(client.Filters).Add("dangling", "true")})
		if err != nil {
			return err
		}
		// The report also lists layers, so count the images themselves.
		after, err := api.ImageList(ctx, client.ImageListOptions{})
		if err != nil {
			return err
		}
		out = PruneResult{Removed: countGone(before.Items, after.Items), Reclaimed: int64(res.Report.SpaceReclaimed)}
		return nil
	})
	return out, actionErr(ctx, err, PruneTimeout, time.Since(start) >= PruneTimeout)
}

func usedBy(ctrs []container.Summary, imageID string) bool {
	for _, ct := range ctrs {
		if ct.ImageID == imageID || ct.Image == imageID {
			return true
		}
	}
	return false
}

// realNames drops the "<none>" placeholders from RepoTags.
func realNames(refs []string) []string {
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		if r != "" && !strings.Contains(r, "<none>") {
			out = append(out, r)
		}
	}
	return out
}

func countGone(before, after []image.Summary) int {
	left := make(map[string]bool, len(after))
	for _, s := range after {
		left[s.ID] = true
	}
	gone := map[string]bool{}
	for _, s := range before {
		if !left[s.ID] {
			gone[s.ID] = true
		}
	}
	return len(gone)
}

// digestRef is the "repo@sha256:…" name of an image pulled by digest, or "".
// Podman lists it in RepoTags, Docker only in RepoDigests.
func digestRef(s image.Summary) string {
	for _, refs := range [][]string{s.RepoTags, s.RepoDigests} {
		for _, r := range realNames(refs) {
			if strings.Contains(r, "@") {
				return r
			}
		}
	}
	return ""
}
