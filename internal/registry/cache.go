package registry

import (
	"context"
	"errors"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Fetcher lists a repository's tags; *Client in production.
type Fetcher interface {
	Tags(ctx context.Context, repo Repo) (tags []string, truncated bool, err error)
}

// List is one repository's tag list.
type List struct {
	Tags      []string // shared with the cache: read only
	Truncated bool
	FetchedAt time.Time
	Cached    bool // served from the cache
}

const (
	// DefaultTTL is how long a fetched list is served from the cache (AC 5).
	DefaultTTL = time.Hour
	// minRateLimitHold is the shortest time a 429 is remembered.
	minRateLimitHold = time.Minute
	// maxEntries bounds the cache; the oldest entry is evicted first.
	maxEntries = 256
)

type entry struct {
	list      List      // zero FetchedAt: no list yet
	limited   *Error    // last 429, while held
	holdUntil time.Time // limited applies until then
	touched   time.Time // for eviction
}

// Cache keeps tag lists in memory for TTL. A rate-limit error is remembered
// until its Retry-After (at least a minute) and returned instead of a request,
// even on refresh, but a list that is still fresh is served all the same.
// Other errors are not cached. Concurrent misses for one repository share a
// single fetch.
type Cache struct {
	Fetch Fetcher
	TTL   time.Duration    // 0 = DefaultTTL
	Now   func() time.Time // nil = time.Now

	mu      sync.Mutex
	entries map[string]*entry
	group   singleflight.Group
}

func (c *Cache) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Cache) ttl() time.Duration {
	if c.TTL > 0 {
		return c.TTL
	}
	return DefaultTTL
}

// Tags returns repo's tag list. refresh skips a cached list (but not a
// pending rate-limit hold) and replaces it.
func (c *Cache) Tags(ctx context.Context, repo Repo, refresh bool) (List, error) {
	key := repo.Key()
	now := c.now()
	c.mu.Lock()
	if e := c.entries[key]; e != nil {
		if !refresh && !e.list.FetchedAt.IsZero() && now.Sub(e.list.FetchedAt) < c.ttl() {
			e.touched = now
			l := e.list
			l.Cached = true
			c.mu.Unlock()
			return l, nil
		}
		if e.limited != nil && now.Before(e.holdUntil) {
			err := *e.limited
			err.RetryAfter = e.holdUntil.Sub(now)
			c.mu.Unlock()
			return List{}, &err
		}
	}
	c.mu.Unlock()

	v, err, _ := c.group.Do(key, func() (any, error) {
		// The fetch outlives a caller that gives up: others may share it.
		tags, truncated, err := c.Fetch.Tags(context.WithoutCancel(ctx), repo)
		if err != nil {
			c.remember(key, err)
			return nil, err
		}
		l := List{Tags: tags, Truncated: truncated, FetchedAt: c.now()}
		c.store(key, l)
		return l, nil
	})
	if err != nil {
		return List{}, err
	}
	return v.(List), nil
}

func (c *Cache) store(key string, l List) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entry(key).list = l
	c.entries[key].limited = nil
}

// remember holds a rate-limit error; other errors aren't cached.
func (c *Cache) remember(key string, err error) {
	var re *Error
	if !errors.As(err, &re) || re.Code != CodeRateLimited {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entry(key)
	e.limited = re
	e.holdUntil = c.now().Add(max(re.RetryAfter, minRateLimitHold))
}

// entry returns key's entry, creating it and evicting the least recently
// used one when full. Callers hold mu.
func (c *Cache) entry(key string) *entry {
	if c.entries == nil {
		c.entries = map[string]*entry{}
	}
	now := c.now()
	if e := c.entries[key]; e != nil {
		e.touched = now
		return e
	}
	if len(c.entries) >= maxEntries {
		oldest := ""
		for k, e := range c.entries {
			if oldest == "" || e.touched.Before(c.entries[oldest].touched) {
				oldest = k
			}
		}
		delete(c.entries, oldest)
	}
	e := &entry{touched: now}
	c.entries[key] = e
	return e
}
