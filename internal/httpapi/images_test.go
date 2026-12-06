package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

var sampleImages = []engine.Image{
	{
		ID:         "sha256:a8758716bb6aa4d90071160d27028fe4eaee7ce8166221a97d30440c8eac2be6",
		Tags:       []engine.ImageTag{{Repository: "nginx", Tag: "1.25.3"}, {Repository: "nginx", Tag: "latest"}},
		Size:       187_000_000,
		Created:    time.Date(2024, 2, 14, 10, 21, 7, 0, time.UTC),
		Containers: 2,
	},
	{ID: "sha256:0b1f3c9e77aa", Tags: nil, Size: 96_400_000}, // untagged, created unknown
}

func TestImages_List(t *testing.T) {
	e := newAuthServerWith(t, fakeRuntime{info: dockerInfo, images: sampleImages})
	rec := e.do(http.MethodGet, "/api/images", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	want := `{"images":[` +
		`{"id":"sha256:a8758716bb6aa4d90071160d27028fe4eaee7ce8166221a97d30440c8eac2be6",` +
		`"tags":[{"repository":"nginx","tag":"1.25.3"},{"repository":"nginx","tag":"latest"}],` +
		`"size":187000000,"created":"2024-02-14T10:21:07Z","containers":2},` +
		`{"id":"sha256:0b1f3c9e77aa","tags":[],"size":96400000,"created":null,"containers":0}]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body =\n%s\nwant\n%s", got, want)
	}
}

func TestImages_EmptyIsArray(t *testing.T) {
	e := newAuthServerWith(t, fakeRuntime{info: dockerInfo})
	rec := e.do(http.MethodGet, "/api/images", "", withCookie(e.adminToken(t)))
	var body map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("code = %d body = %s err = %v", rec.Code, rec.Body, err)
	}
	if string(body["images"]) != "[]" {
		t.Errorf("images = %s, want []", body["images"])
	}
}

func TestImages_Unavailable503(t *testing.T) {
	e := newAuthServerWith(t, noRuntime)
	rec := e.do(http.MethodGet, "/api/images", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != "runtime_unavailable" {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestImages_EngineError500(t *testing.T) {
	e := newAuthServerWith(t, fakeRuntime{info: dockerInfo, listErr: errors.New("storage driver broke")})
	rec := e.do(http.MethodGet, "/api/images", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusInternalServerError || errorCode(t, rec) != "internal" {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestImages_SignedOut401(t *testing.T) {
	e := newAuthServer(t)
	if rec := e.do(http.MethodGet, "/api/images", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d", rec.Code)
	}
}

func TestImages_MustChangePassword403(t *testing.T) {
	e := newAuthServer(t)
	token := e.createUser(t, "alice")
	rec := e.do(http.MethodGet, "/api/images", "", withCookie(token))
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "password_change_required" {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestImages_RegularUserAllowed(t *testing.T) {
	e := newAuthServer(t)
	token := e.createUser(t, "alice")
	e.clearFlag(t, "alice")
	if rec := e.do(http.MethodGet, "/api/images", "", withCookie(token)); rec.Code != http.StatusOK {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}

var sampleDetail = engine.ImageDetail{
	ID:         "sha256:" + nginxHexID,
	Tags:       []engine.ImageTag{{Repository: "nginx", Tag: "1.25.3"}},
	Size:       187_000_000,
	Created:    time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC),
	Containers: []engine.ContainerRef{{ID: "c1", Name: "web", State: "running"}},
}

func TestImageDetail_OK(t *testing.T) {
	var gotID string
	e := newAuthServerWith(t, fakeRuntime{info: dockerInfo, detail: sampleDetail, detailID: &gotID})
	rec := e.do(http.MethodGet, "/api/images/"+nginxHexID, "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	want := `{"image":{"id":"sha256:` + nginxHexID + `","tags":[{"repository":"nginx","tag":"1.25.3"}],` +
		`"size":187000000,"created":"2026-11-28T10:00:00Z","containers":[{"id":"c1","name":"web","state":"running"}]}}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body =\n%s\nwant\n%s", got, want)
	}
	if gotID != nginxHexID {
		t.Errorf("engine called with %q", gotID)
	}
}

// An untagged, unused image still sends arrays, and null for an unknown date.
func TestImageDetail_EmptyArrays(t *testing.T) {
	e := newAuthServerWith(t, fakeRuntime{info: dockerInfo, detail: engine.ImageDetail{ID: "sha256:" + nginxHexID, Size: 1}})
	rec := e.do(http.MethodGet, "/api/images/"+nginxHexID, "", withCookie(e.adminToken(t)))
	want := `{"image":{"id":"sha256:` + nginxHexID + `","tags":[],"size":1,"created":null,"containers":[]}}`
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
		t.Errorf("code = %d body =\n%s\nwant\n%s", rec.Code, got, want)
	}
}

func TestImageDetail_InvalidID400(t *testing.T) {
	e := newAuthServerWith(t, fakeRuntime{info: dockerInfo, detail: sampleDetail})
	token := e.adminToken(t)
	for _, id := range []string{strings.ToUpper(nginxHexID), nginxHexID[:12], "sha256:" + nginxHexID, nginxHexID + "0", "zz" + nginxHexID[2:]} {
		rec := e.do(http.MethodGet, "/api/images/"+id, "", withCookie(token))
		if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "invalid_id" {
			t.Errorf("%s: code = %d body = %s", id, rec.Code, rec.Body)
		}
	}
}

func TestImageDetail_NotFound404(t *testing.T) {
	e := newAuthServerWith(t, fakeRuntime{info: dockerInfo, detailErr: fmt.Errorf("%w: x", engine.ErrImageNotFound)})
	rec := e.do(http.MethodGet, "/api/images/"+nginxHexID, "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusNotFound || errorCode(t, rec) != "not_found" {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestImageDetail_Unavailable503(t *testing.T) {
	e := newAuthServerWith(t, noRuntime)
	rec := e.do(http.MethodGet, "/api/images/"+nginxHexID, "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != "runtime_unavailable" {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestImageDetail_SignedOut401(t *testing.T) {
	e := newAuthServer(t)
	if rec := e.do(http.MethodGet, "/api/images/"+nginxHexID, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d", rec.Code)
	}
}
