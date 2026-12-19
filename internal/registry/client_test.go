package registry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeRegistry is an httptest TLS registry for one repository, "library/nginx".
type fakeRegistry struct {
	srv      *httptest.Server
	needAuth bool                                              // tags/list needs a Bearer token
	realm    string                                            // challenge realm; default: the server's /token
	pages    [][]string                                        // one entry per page
	tags     func(w http.ResponseWriter, r *http.Request) bool // optional override; true = handled
	tokens   atomic.Int32
	lists    atomic.Int32
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	f := &fakeRegistry{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /token", func(w http.ResponseWriter, r *http.Request) {
		f.tokens.Add(1)
		if r.Header.Get("Authorization") != "" {
			t.Error("token request carried credentials")
		}
		if got := r.URL.Query().Get("scope"); got != "repository:library/nginx:pull" {
			t.Errorf("scope = %q", got)
		}
		if got := r.URL.Query().Get("service"); got != "registry.test" {
			t.Errorf("service = %q", got)
		}
		fmt.Fprint(w, `{"token":"anon-token"}`)
	})
	mux.HandleFunc("GET /v2/library/nginx/tags/list", func(w http.ResponseWriter, r *http.Request) {
		f.lists.Add(1)
		if f.needAuth && r.Header.Get("Authorization") != "Bearer anon-token" {
			realm := f.realm
			if realm == "" {
				realm = f.srv.URL + "/token"
			}
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s",service="registry.test",scope="repository:library/nginx:pull"`, realm))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if f.tags != nil && f.tags(w, r) {
			return
		}
		page := 0
		if last := r.URL.Query().Get("last"); last != "" {
			fmt.Sscanf(last, "p%d", &page)
		}
		if r.URL.Query().Get("n") != "1000" {
			t.Errorf("n = %q", r.URL.Query().Get("n"))
		}
		if page+1 < len(f.pages) {
			w.Header().Set("Link", fmt.Sprintf(`</v2/library/nginx/tags/list?last=p%d&n=1000>; rel="next"`, page+1))
		}
		var tags []string
		if page < len(f.pages) {
			tags = f.pages[page]
		}
		quoted := make([]string, len(tags))
		for i, s := range tags {
			quoted[i] = `"` + s + `"`
		}
		fmt.Fprintf(w, `{"name":"library/nginx","tags":[%s]}`, strings.Join(quoted, ","))
	})
	f.srv = httptest.NewTLSServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeRegistry) client() *Client {
	u, _ := url.Parse(f.srv.URL)
	return &Client{HTTP: f.srv.Client(), AuthHosts: []string{u.Host}, MaxTags: 20_000, MaxPages: 250}
}

func (f *fakeRegistry) repo() Repo {
	return Repo{Host: "docker.io", API: f.srv.URL, Path: "library/nginx", Label: "Docker Hub"}
}

func wantCode(t *testing.T, err error, code Code) *Error {
	t.Helper()
	var re *Error
	if !errors.As(err, &re) || re.Code != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
	return re
}

func TestTagsAnonymousToken(t *testing.T) {
	f := newFakeRegistry(t)
	f.needAuth = true
	f.pages = [][]string{{"1.25.3", "latest"}}
	tags, truncated, err := f.client().Tags(context.Background(), f.repo())
	if err != nil || truncated || !reflect.DeepEqual(tags, []string{"1.25.3", "latest"}) {
		t.Fatalf("Tags = %v, %v, %v", tags, truncated, err)
	}
	if f.tokens.Load() != 1 || f.lists.Load() != 2 {
		t.Errorf("tokens = %d lists = %d", f.tokens.Load(), f.lists.Load())
	}
}

func TestTagsNoAuthNeeded(t *testing.T) {
	f := newFakeRegistry(t)
	f.pages = [][]string{{"1"}}
	if _, _, err := f.client().Tags(context.Background(), f.repo()); err != nil || f.tokens.Load() != 0 {
		t.Fatalf("err = %v tokens = %d", err, f.tokens.Load())
	}
}

func TestTagsPagination(t *testing.T) {
	f := newFakeRegistry(t)
	f.needAuth = true
	f.pages = [][]string{{"a", "b"}, {"c"}, {"d"}}
	tags, truncated, err := f.client().Tags(context.Background(), f.repo())
	if err != nil || truncated || !reflect.DeepEqual(tags, []string{"a", "b", "c", "d"}) {
		t.Fatalf("Tags = %v, %v, %v", tags, truncated, err)
	}
	if f.tokens.Load() != 1 {
		t.Errorf("token fetched %d times, want once", f.tokens.Load())
	}

	c := f.client()
	c.MaxPages = 2
	tags, truncated, err = c.Tags(context.Background(), f.repo())
	if err != nil || !truncated || !reflect.DeepEqual(tags, []string{"a", "b", "c"}) {
		t.Fatalf("page-capped Tags = %v, %v, %v", tags, truncated, err)
	}

	c = f.client()
	c.MaxTags = 2 // reached after the first page
	tags, truncated, err = c.Tags(context.Background(), f.repo())
	if err != nil || !truncated || !reflect.DeepEqual(tags, []string{"a", "b"}) {
		t.Fatalf("tag-capped Tags = %v, %v, %v", tags, truncated, err)
	}

	c = f.client()
	c.MaxTags = 4 // the whole list: not truncated
	if _, truncated, err = c.Tags(context.Background(), f.repo()); err != nil || truncated {
		t.Fatalf("exact cap: truncated = %v, %v", truncated, err)
	}
}

func TestTagsLinkOtherHostIgnored(t *testing.T) {
	f := newFakeRegistry(t)
	f.tags = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Link", `<https://evil.example/v2/x/tags/list?last=a>; rel="next"`)
		fmt.Fprint(w, `{"tags":["a"]}`)
		return true
	}
	tags, truncated, err := f.client().Tags(context.Background(), f.repo())
	if err != nil || truncated || !reflect.DeepEqual(tags, []string{"a"}) {
		t.Fatalf("Tags = %v, %v, %v", tags, truncated, err)
	}
}

func TestTagsRealmNotAllowed(t *testing.T) {
	f := newFakeRegistry(t)
	f.needAuth = true
	f.realm = "https://evil.example/token"
	_, _, err := f.client().Tags(context.Background(), f.repo())
	wantCode(t, err, CodeBadResponse)
	if f.tokens.Load() != 0 {
		t.Error("token fetched from a realm outside the allowlist")
	}
}

func TestTagsStatusCodes(t *testing.T) {
	tests := []struct {
		status int
		header string
		code   Code
		retry  time.Duration
	}{
		{http.StatusTooManyRequests, "240", CodeRateLimited, 240 * time.Second},
		{http.StatusTooManyRequests, "", CodeRateLimited, 0},
		{http.StatusNotFound, "", CodeNotFound, 0},
		{http.StatusForbidden, "", CodeUnauthorized, 0},
		{http.StatusBadGateway, "", CodeBadResponse, 0},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.status, tt.header), func(t *testing.T) {
			f := newFakeRegistry(t)
			f.tags = func(w http.ResponseWriter, r *http.Request) bool {
				if tt.header != "" {
					w.Header().Set("Retry-After", tt.header)
				}
				w.WriteHeader(tt.status)
				return true
			}
			_, _, err := f.client().Tags(context.Background(), f.repo())
			re := wantCode(t, err, tt.code)
			if re.Status != tt.status || re.RetryAfter != tt.retry {
				t.Errorf("Error = %+v", re)
			}
		})
	}
}

func TestTagsUnauthorizedAfterToken(t *testing.T) {
	f := newFakeRegistry(t)
	f.needAuth = true
	f.tags = func(w http.ResponseWriter, r *http.Request) bool {
		w.WriteHeader(http.StatusUnauthorized) // the anonymous token has no access: private repo
		return true
	}
	_, _, err := f.client().Tags(context.Background(), f.repo())
	wantCode(t, err, CodeUnauthorized)
	if f.tokens.Load() != 1 {
		t.Errorf("tokens = %d, want 1 (no retry loop)", f.tokens.Load())
	}
}

func TestTagsNullTags(t *testing.T) {
	f := newFakeRegistry(t)
	f.tags = func(w http.ResponseWriter, r *http.Request) bool {
		fmt.Fprint(w, `{"name":"library/nginx","tags":null}`)
		return true
	}
	tags, _, err := f.client().Tags(context.Background(), f.repo())
	if err != nil || tags == nil || len(tags) != 0 {
		t.Fatalf("Tags = %#v, %v", tags, err)
	}
}

func TestTagsBadBodies(t *testing.T) {
	for name, write := range map[string]func(w http.ResponseWriter){
		"not json":  func(w http.ResponseWriter) { fmt.Fprint(w, "<html>") },
		"too large": func(w http.ResponseWriter) { fmt.Fprint(w, `{"tags":["`+strings.Repeat("a", maxBody)+`"]}`) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRegistry(t)
			f.tags = func(w http.ResponseWriter, r *http.Request) bool { write(w); return true }
			_, _, err := f.client().Tags(context.Background(), f.repo())
			wantCode(t, err, CodeBadResponse)
		})
	}
}

func TestTagsTimeout(t *testing.T) {
	f := newFakeRegistry(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	f.tags = func(w http.ResponseWriter, r *http.Request) bool {
		select {
		case <-release:
		case <-r.Context().Done():
		}
		return true
	}
	c := f.client()
	c.Timeout = 50 * time.Millisecond
	_, _, err := c.Tags(context.Background(), f.repo())
	wantCode(t, err, CodeUnreachable)
}

func TestParseBearer(t *testing.T) {
	got, ok := parseBearer(`Bearer realm="https://auth.docker.io/token",service="registry.docker.io",scope="repository:library/nginx:pull"`)
	want := map[string]string{"realm": "https://auth.docker.io/token", "service": "registry.docker.io", "scope": "repository:library/nginx:pull"}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("parseBearer = %v, %v", got, ok)
	}
	got, ok = parseBearer(`bearer realm="https://quay.io/v2/auth", service=quay.io`)
	if !ok || got["service"] != "quay.io" || got["realm"] != "https://quay.io/v2/auth" {
		t.Errorf("parseBearer unquoted = %v, %v", got, ok)
	}
	for _, bad := range []string{"", "Basic realm=x", `Bearer service="x"`, `Bearer realm="unterminated`} {
		if _, ok := parseBearer(bad); ok {
			t.Errorf("parseBearer(%q) ok", bad)
		}
	}
}

func TestRetryAfterDate(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	if got := retryAfter(now.Add(90*time.Second).Format(http.TimeFormat), now); got != 90*time.Second {
		t.Errorf("retryAfter = %v", got)
	}
	if got := retryAfter("soon", now); got != 0 {
		t.Errorf("retryAfter(bad) = %v", got)
	}
}
