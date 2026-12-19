package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/registry"
)

// fakeRegistryTags resolves refs for real and returns canned lists or errors.
type fakeRegistryTags struct {
	tags    []string
	err     error
	cached  bool
	refresh []bool // the refresh flag of every call
}

func (f *fakeRegistryTags) Tags(_ context.Context, ref string, refresh bool) (registry.Result, error) {
	f.refresh = append(f.refresh, refresh)
	repo, tag, err := registry.Resolve(ref)
	if err != nil {
		return registry.Result{}, err
	}
	if f.err != nil {
		return registry.Result{Repo: repo, Current: tag}, f.err
	}
	l := registry.List{Tags: f.tags, FetchedAt: time.Date(2026, 12, 19, 10, 3, 12, 0, time.FixedZone("x", 3600)), Cached: f.cached}
	return registry.Result{Repo: repo, Current: tag, List: l, Groups: registry.Classify(tag, f.tags)}, nil
}

func newRegistryEnv(t *testing.T, f *fakeRegistryTags) *authEnv {
	t.Helper()
	return newAuthServerDeps(t, fakeRuntime{info: dockerInfo}, func(d *Deps) { d.Registry = f })
}

func TestRegistryTags_OK(t *testing.T) {
	f := &fakeRegistryTags{tags: []string{"1.25.4", "1.27.3", "2.0.0", "latest"}, cached: true}
	e := newRegistryEnv(t, f)
	rec := e.do(http.MethodGet, "/api/registry/tags?ref=nginx:1.25.3", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	want := `{"ref":"nginx:1.25.3","repository":"docker.io/library/nginx","registry":"Docker Hub","current":"1.25.3",` +
		`"versioned":true,"fetchedAt":"2026-12-19T09:03:12Z","cached":true,"truncated":false,` +
		`"sameMinor":["1.25.4"],"sameMajor":["1.27.3"],"newerMajor":["2.0.0"],"versions":[],"other":["latest"]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body =\n%s\nwant\n%s", got, want)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
}

func TestRegistryTags_EmptyListsAreArrays(t *testing.T) {
	e := newRegistryEnv(t, &fakeRegistryTags{})
	rec := e.do(http.MethodGet, "/api/registry/tags?ref=nginx:latest", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "null") {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestRegistryTags_Refresh(t *testing.T) {
	f := &fakeRegistryTags{}
	e := newRegistryEnv(t, f)
	tok := e.adminToken(t)
	e.do(http.MethodGet, "/api/registry/tags?ref=nginx:1&refresh=1", "", withCookie(tok))
	e.do(http.MethodGet, "/api/registry/tags?ref=nginx:1", "", withCookie(tok))
	if len(f.refresh) != 2 || !f.refresh[0] || f.refresh[1] {
		t.Errorf("refresh flags = %v", f.refresh)
	}
}

func TestRegistryTags_InvalidRef(t *testing.T) {
	e := newRegistryEnv(t, &fakeRegistryTags{})
	tok := e.adminToken(t)
	for _, q := range []string{"", "?ref=", "?ref=nginx", "?ref=NGINX:1"} {
		rec := e.do(http.MethodGet, "/api/registry/tags"+q, "", withCookie(tok))
		if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "invalid_ref" {
			t.Errorf("%q: code = %d body = %s", q, rec.Code, rec.Body)
		}
	}
}

func TestRegistryTags_Unsupported(t *testing.T) {
	e := newRegistryEnv(t, &fakeRegistryTags{})
	rec := e.do(http.MethodGet, "/api/registry/tags?ref=registry.example.com/team/api:2.1.0", "", withCookie(e.adminToken(t)))
	want := `{"error":"registry","code":"unsupported_registry","registry":"","repository":"","host":"registry.example.com","retryAfter":0}`
	if rec.Code != http.StatusUnprocessableEntity || strings.TrimSpace(rec.Body.String()) != want {
		t.Errorf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestRegistryTags_RegistryErrors(t *testing.T) {
	tests := []struct {
		err  *registry.Error
		ref  string
		want string
	}{
		{&registry.Error{Code: registry.CodeRateLimited, Status: 429, RetryAfter: 239500 * time.Millisecond}, "nginx:1",
			`{"error":"registry","code":"rate_limited","registry":"Docker Hub","repository":"nginx","host":"","retryAfter":240}`},
		{&registry.Error{Code: registry.CodeNotFound, Status: 404}, "acme/api:1.3.0",
			`{"error":"registry","code":"not_found","registry":"Docker Hub","repository":"acme/api","host":"","retryAfter":0}`},
		{&registry.Error{Code: registry.CodeUnauthorized, Status: 401}, "ghcr.io/o/n:1",
			`{"error":"registry","code":"unauthorized","registry":"ghcr.io","repository":"ghcr.io/o/n","host":"","retryAfter":0}`},
		{&registry.Error{Code: registry.CodeUnreachable, Err: errors.New("dial")}, "quay.io/o/n:1",
			`{"error":"registry","code":"unreachable","registry":"quay.io","repository":"quay.io/o/n","host":"","retryAfter":0}`},
		{&registry.Error{Code: registry.CodeBadResponse, Status: 500}, "nginx:1",
			`{"error":"registry","code":"bad_response","registry":"Docker Hub","repository":"nginx","host":"","retryAfter":0}`},
	}
	for _, tt := range tests {
		t.Run(string(tt.err.Code), func(t *testing.T) {
			e := newRegistryEnv(t, &fakeRegistryTags{err: tt.err})
			rec := e.do(http.MethodGet, "/api/registry/tags?ref="+tt.ref, "", withCookie(e.adminToken(t)))
			if rec.Code != http.StatusBadGateway || strings.TrimSpace(rec.Body.String()) != tt.want {
				t.Errorf("code = %d body =\n%s\nwant\n%s", rec.Code, rec.Body, tt.want)
			}
		})
	}
}

func TestRegistryTags_Internal(t *testing.T) {
	e := newRegistryEnv(t, &fakeRegistryTags{err: errors.New("boom")})
	rec := e.do(http.MethodGet, "/api/registry/tags?ref=nginx:1", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusInternalServerError || errorCode(t, rec) != "internal" {
		t.Errorf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestRegistryTags_NeedsSession(t *testing.T) {
	e := newRegistryEnv(t, &fakeRegistryTags{})
	rec := e.do(http.MethodGet, "/api/registry/tags?ref=nginx:1", "")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("code = %d", rec.Code)
	}
}
