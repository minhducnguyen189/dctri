package selfupdate

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/minhducnguyen189/dctri/internal/registry"
)

const (
	// Repository is where dctri's releases are published.
	Repository = "ghcr.io/minhducnguyen189/dctri"
	// ImageRef is the only tag that can be updated in one click.
	ImageRef = Repository + ":latest"

	releaseURL = "https://github.com/minhducnguyen189/dctri/releases/tag/v"
	checkEvery = 24 * time.Hour
)

// ReleaseURL is the page with a version's release notes.
func ReleaseURL(version string) string { return releaseURL + version }

// stable parses a release version, "1.2.0". "1.2", "1.2.0-rc1", "v1.2.0",
// "dev" and "edge-1a2b3c4" are not.
func stable(v string) (registry.Version, bool) {
	p, ok := registry.ParseVersion(v)
	return p, ok && !p.V && p.Suffix == "" && len(p.Parts) == 3
}

// newer reports whether version is a release after current, also a release.
func newer(version, current string) bool {
	v, ok := stable(version)
	c, cok := stable(current)
	return ok && cok && v.Compare(c) > 0
}

// newest returns the highest release in tags after current, or "".
func newest(current string, tags []string) string {
	best := ""
	for _, t := range tags {
		if newer(t, current) && (best == "" || newer(t, best)) {
			best = t
		}
	}
	return best
}

// Tags is registry.Service in production.
type Tags interface {
	Tags(ctx context.Context, ref string, refresh bool) (registry.Result, error)
}

// Checker looks for a newer release at startup and once a day.
type Checker struct {
	Registry Tags
	Current  string
	Enabled  bool
	Logger   *slog.Logger

	mu     sync.Mutex
	latest string
}

// Latest is the newest release after the running version, or "".
func (c *Checker) Latest() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.latest
}

// Run checks until ctx ends. It makes no request when the check is disabled
// or the running version isn't a release.
func (c *Checker) Run(ctx context.Context) {
	if _, ok := stable(c.Current); !ok || !c.Enabled {
		return
	}
	tick := time.NewTicker(checkEvery)
	defer tick.Stop()
	for {
		c.check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (c *Checker) check(ctx context.Context) {
	res, err := c.Registry.Tags(ctx, ImageRef, true)
	if err != nil {
		if ctx.Err() == nil {
			c.Logger.Warn("could not check for a new dctri version", "err", err)
		}
		return // keep what the last check found
	}
	latest := newest(c.Current, res.List.Tags)
	c.mu.Lock()
	changed := latest != c.latest
	c.latest = latest
	c.mu.Unlock()
	if changed && latest != "" {
		c.Logger.Info("a new dctri version is available", "current", c.Current, "latest", latest)
	}
}
