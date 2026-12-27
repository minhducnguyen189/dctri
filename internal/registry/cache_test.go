package registry

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeFetcher struct {
	calls atomic.Int32
	tags  []string
	err   error
	gate  chan struct{} // when set, every fetch waits for it
}

func (f *fakeFetcher) Tags(ctx context.Context, repo Repo) ([]string, bool, error) {
	f.calls.Add(1)
	if f.gate != nil {
		<-f.gate
	}
	return f.tags, false, f.err
}

type clock struct{ t time.Time }

func (c *clock) Now() time.Time           { return c.t }
func (c *clock) add(d time.Duration)      { c.t = c.t.Add(d) }
func newClock() *clock                    { return &clock{t: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)} }
func repoFor(path string) Repo            { return Repo{Host: "docker.io", Path: path} }
func newCache(f Fetcher, c *clock) *Cache { return &Cache{Fetch: f, Now: c.Now} }

func TestCacheHitWithinTTL(t *testing.T) {
	f, c := &fakeFetcher{tags: []string{"1"}}, newClock()
	cache := newCache(f, c)
	first, err := cache.Tags(context.Background(), repoFor("a"), false)
	if err != nil || first.Cached || !first.FetchedAt.Equal(c.t) {
		t.Fatalf("first = %+v, %v", first, err)
	}
	c.add(59 * time.Minute)
	second, err := cache.Tags(context.Background(), repoFor("a"), false)
	if err != nil || !second.Cached || !second.FetchedAt.Equal(first.FetchedAt) || !reflect.DeepEqual(second.Tags, []string{"1"}) {
		t.Fatalf("second = %+v, %v", second, err)
	}
	if f.calls.Load() != 1 {
		t.Errorf("calls = %d", f.calls.Load())
	}
}

func TestCacheExpiredRefetches(t *testing.T) {
	f, c := &fakeFetcher{tags: []string{"1"}}, newClock()
	cache := newCache(f, c)
	_, _ = cache.Tags(context.Background(), repoFor("a"), false)
	c.add(time.Hour)
	l, err := cache.Tags(context.Background(), repoFor("a"), false)
	if err != nil || l.Cached || f.calls.Load() != 2 {
		t.Fatalf("l = %+v err = %v calls = %d", l, err, f.calls.Load())
	}
}

func TestCacheRefreshBypasses(t *testing.T) {
	f, c := &fakeFetcher{tags: []string{"1"}}, newClock()
	cache := newCache(f, c)
	_, _ = cache.Tags(context.Background(), repoFor("a"), false)
	c.add(time.Minute)
	f.tags = []string{"1", "2"}
	l, err := cache.Tags(context.Background(), repoFor("a"), true)
	if err != nil || l.Cached || len(l.Tags) != 2 || !l.FetchedAt.Equal(c.t) {
		t.Fatalf("refresh = %+v, %v", l, err)
	}
	if l, _ = cache.Tags(context.Background(), repoFor("a"), false); !l.Cached || len(l.Tags) != 2 {
		t.Errorf("after refresh = %+v", l)
	}
}

func TestCacheRateLimitHeld(t *testing.T) {
	f, c := &fakeFetcher{err: &Error{Code: CodeRateLimited, Status: 429, RetryAfter: 10 * time.Second}}, newClock()
	cache := newCache(f, c)
	_, err := cache.Tags(context.Background(), repoFor("a"), false)
	wantCode(t, err, CodeRateLimited)

	c.add(30 * time.Second) // held for at least a minute, even on refresh
	_, err = cache.Tags(context.Background(), repoFor("a"), true)
	if re := wantCode(t, err, CodeRateLimited); re.RetryAfter != 30*time.Second {
		t.Errorf("RetryAfter = %v, want the remaining 30s", re.RetryAfter)
	}
	if f.calls.Load() != 1 {
		t.Fatalf("calls during hold = %d", f.calls.Load())
	}

	c.add(30 * time.Second)
	f.err, f.tags = nil, []string{"1"}
	if l, err := cache.Tags(context.Background(), repoFor("a"), false); err != nil || len(l.Tags) != 1 || f.calls.Load() != 2 {
		t.Fatalf("after hold = %+v, %v, calls %d", l, err, f.calls.Load())
	}
}

func TestCacheLongRetryAfterHeld(t *testing.T) {
	f, c := &fakeFetcher{err: &Error{Code: CodeRateLimited, RetryAfter: 5 * time.Minute}}, newClock()
	cache := newCache(f, c)
	_, _ = cache.Tags(context.Background(), repoFor("a"), false)
	c.add(4 * time.Minute)
	_, _ = cache.Tags(context.Background(), repoFor("a"), false)
	if f.calls.Load() != 1 {
		t.Errorf("calls = %d, want the 5 min hold respected", f.calls.Load())
	}
}

func TestCacheOtherErrorsNotCached(t *testing.T) {
	for _, err := range []error{&Error{Code: CodeNotFound}, &Error{Code: CodeUnreachable}, errors.New("boom")} {
		f, c := &fakeFetcher{err: err}, newClock()
		cache := newCache(f, c)
		_, _ = cache.Tags(context.Background(), repoFor("a"), false)
		_, _ = cache.Tags(context.Background(), repoFor("a"), false)
		if f.calls.Load() != 2 {
			t.Errorf("%v: calls = %d, want 2", err, f.calls.Load())
		}
	}
}

func TestCacheConcurrentMissesShareFetch(t *testing.T) {
	f, c := &fakeFetcher{tags: []string{"1"}, gate: make(chan struct{})}, newClock()
	cache := newCache(f, c)
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := cache.Tags(context.Background(), repoFor("a"), false); err != nil {
				t.Error(err)
			}
		}()
	}
	for f.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond) // let the others join the flight
	close(f.gate)
	wg.Wait()
	if f.calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", f.calls.Load())
	}
}

func TestCacheEvictsOldest(t *testing.T) {
	f, c := &fakeFetcher{tags: []string{"1"}}, newClock()
	cache := newCache(f, c)
	for i := range maxEntries + 1 {
		c.add(time.Second)
		_, _ = cache.Tags(context.Background(), repoFor(fmt.Sprint("r", i)), false)
	}
	if len(cache.entries) != maxEntries {
		t.Fatalf("entries = %d", len(cache.entries))
	}
	if _, ok := cache.entries["docker.io/r0"]; ok {
		t.Error("oldest entry kept")
	}
}

func TestServiceTags(t *testing.T) {
	f := &fakeFetcher{tags: []string{"1.25.4", "1.26.0", "latest"}}
	s := &Service{Cache: newCache(f, newClock())}
	r, err := s.Tags(context.Background(), "nginx:1.25.3", false)
	if err != nil || r.Current != "1.25.3" || r.Repo.Path != "library/nginx" ||
		!reflect.DeepEqual(r.Groups.SameMinor, []string{"1.25.4"}) || !reflect.DeepEqual(r.Groups.Other, []string{"latest"}) {
		t.Fatalf("Tags = %+v, %v", r, err)
	}
	if _, err := s.Tags(context.Background(), "registry.example.com/x:1", false); f.calls.Load() != 1 {
		t.Errorf("unsupported registry fetched: %v", err)
	}
}

func TestCacheRateLimitedRefreshKeepsServingTheCachedList(t *testing.T) {
	f, c := &fakeFetcher{tags: []string{"1"}}, newClock()
	cache := newCache(f, c)
	_, _ = cache.Tags(context.Background(), repoFor("a"), false)

	f.err = &Error{Code: CodeRateLimited, Status: 429}
	_, err := cache.Tags(context.Background(), repoFor("a"), true)
	wantCode(t, err, CodeRateLimited)

	// Reopening the tab doesn't ask the registry, so the hold doesn't matter.
	l, err := cache.Tags(context.Background(), repoFor("a"), false)
	if err != nil || !l.Cached || len(l.Tags) != 1 {
		t.Fatalf("reopen during the hold = %+v, %v; want the cached list", l, err)
	}
	if _, err = cache.Tags(context.Background(), repoFor("a"), true); err == nil || f.calls.Load() != 2 {
		t.Errorf("refresh during the hold: err = %v, calls = %d", err, f.calls.Load())
	}
}
