package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
)

const nginxHexID = "a8758716bb6aa4d90071160d27028fe4eaee7ce8166221a97d30440c8eac2be6"

var sampleContainers = []engine.Container{
	{
		ID: "c1", Name: "web", Image: "nginx:1.25.3", ImageID: "sha256:" + nginxHexID, ImageExists: true,
		State: "running", Status: "Up 3 days", Ports: []string{"0.0.0.0:80→80"}, ComposeProject: "blog",
		Created: time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC),
	},
	{ID: "c3", Name: "old-redis", Image: "redis:latest", ImageID: "sha256:gone", State: "exited", Status: "Exited (0) 3 weeks ago"}, // Ports nil, Created zero
}

// AC 1, 3, 4: every field, ports always an array, created null when unknown.
func TestContainers_List(t *testing.T) {
	e := newAuthServerWith(t, fakeRuntime{info: dockerInfo, containers: sampleContainers})
	rec := e.do(http.MethodGet, "/api/containers", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	want := `{"containers":[` +
		`{"id":"c1","name":"web","image":"nginx:1.25.3","imageId":"sha256:` + nginxHexID + `","imageExists":true,` +
		`"state":"running","status":"Up 3 days","ports":["0.0.0.0:80→80"],"composeProject":"blog","created":"2026-12-03T09:00:00Z","self":false},` +
		`{"id":"c3","name":"old-redis","image":"redis:latest","imageId":"sha256:gone","imageExists":false,` +
		`"state":"exited","status":"Exited (0) 3 weeks ago","ports":[],"composeProject":"","created":null,"self":false}]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body =\n%s\nwant\n%s", got, want)
	}
}

// AC 5: no containers is an empty array, not null.
func TestContainers_EmptyIsArray(t *testing.T) {
	e := newAuthServerWith(t, fakeRuntime{info: dockerInfo})
	rec := e.do(http.MethodGet, "/api/containers", "", withCookie(e.adminToken(t)))
	var body map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("code = %d body = %s err = %v", rec.Code, rec.Body, err)
	}
	if string(body["containers"]) != "[]" {
		t.Errorf("containers = %s, want []", body["containers"])
	}
}

func TestContainers_Unavailable503(t *testing.T) {
	e := newAuthServerWith(t, noRuntime)
	rec := e.do(http.MethodGet, "/api/containers", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != "runtime_unavailable" {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestContainers_EngineError500(t *testing.T) {
	e := newAuthServerWith(t, fakeRuntime{info: dockerInfo, ctrErr: errors.New("boom")})
	rec := e.do(http.MethodGet, "/api/containers", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusInternalServerError || errorCode(t, rec) != "internal" {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}

func TestContainers_SignedOut401(t *testing.T) {
	e := newAuthServer(t)
	if rec := e.do(http.MethodGet, "/api/containers", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d", rec.Code)
	}
}

func TestContainers_RegularUserAllowed(t *testing.T) {
	e := newAuthServer(t)
	token := e.createUser(t, "alice")
	e.clearFlag(t, "alice")
	if rec := e.do(http.MethodGet, "/api/containers", "", withCookie(token)); rec.Code != http.StatusOK {
		t.Fatalf("code = %d body = %s", rec.Code, rec.Body)
	}
}
