package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/pull"
)

const pullID = "01900000-0000-7000-8000-000000000777"

// fakePulls returns canned jobs and records Start requests.
type fakePulls struct {
	job      pull.Job
	created  bool
	startErr error
	started  []pull.Request
	listed   []string
}

func (f *fakePulls) Start(_ context.Context, r pull.Request) (pull.Job, bool, error) {
	f.started = append(f.started, r)
	return f.job, f.created, f.startErr
}

func (f *fakePulls) Get(id string) (pull.Job, error) {
	if id != f.job.ID {
		return pull.Job{}, pull.ErrNotFound
	}
	return f.job, nil
}

func (f *fakePulls) List(repo string) []pull.Job {
	f.listed = append(f.listed, repo)
	if f.job.Repository != repo {
		return nil
	}
	return []pull.Job{f.job}
}

func (f *fakePulls) ActiveRefs() []string {
	if f.job.Active() {
		return []string{f.job.Ref}
	}
	return nil
}

func newPullEnv(t *testing.T, f *fakePulls) *authEnv {
	t.Helper()
	return newAuthServerDeps(t, fakeRuntime{info: dockerInfo}, func(d *Deps) { d.Pulls = f })
}

func runningPull() pull.Job {
	return pull.Job{
		ID: pullID, Ref: "nginx:1.27.3", Repository: "nginx", Tag: "1.27.3", Status: pull.StatusRunning, ScanAfter: true,
		Progress:  engine.PullProgress{Current: 112, Total: 187, Layers: 7, LayersDone: 4},
		StartedAt: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
	}
}

func TestPullsCreate_Created(t *testing.T) {
	f := &fakePulls{job: runningPull(), created: true}
	e := newPullEnv(t, f)
	rec := e.do(http.MethodPost, "/api/pulls", `{"ref":"nginx:1.27.3","scanAfter":true}`, withCookie(e.adminToken(t)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{`"created":true`, `"status":"running"`, `"registry":"Docker Hub"`, `"imageId":null`,
		`"scanId":null`, `"error":null`, `"finishedAt":null`, `"progress":{"current":112,"total":187,"layers":7,"layersDone":4}`} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %s: %s", want, body)
		}
	}
	if len(f.started) != 1 || f.started[0].Ref != "nginx:1.27.3" || !f.started[0].ScanAfter ||
		f.started[0].UserID == "" || f.started[0].Username != adminName {
		t.Fatalf("started = %+v", f.started)
	}
}

func TestPullsCreate_RunningIs200(t *testing.T) {
	e := newPullEnv(t, &fakePulls{job: runningPull()})
	rec := e.do(http.MethodPost, "/api/pulls", `{"ref":"nginx:1.27.3"}`, withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"created":false`) {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
}

func TestPullsCreate_Errors(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		code int
		want string
	}{
		"bad ref": {&pull.BadRequestError{Field: "ref", Reason: "x"}, http.StatusBadRequest, `{"error":"invalid_request","field":"ref"}`},
		"broken":  {errors.New("uuid"), http.StatusInternalServerError, `"internal"`},
	} {
		e := newPullEnv(t, &fakePulls{startErr: tc.err})
		rec := e.do(http.MethodPost, "/api/pulls", `{"ref":"nginx"}`, withCookie(e.adminToken(t)))
		if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: %d %s, want %d %s", name, rec.Code, rec.Body, tc.code, tc.want)
		}
	}
	e := newPullEnv(t, &fakePulls{})
	if rec := e.do(http.MethodPost, "/api/pulls", `{"ref":1}`, withCookie(e.adminToken(t))); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body: code = %d", rec.Code)
	}
}

func TestPullsGet(t *testing.T) {
	j := runningPull()
	done := time.Date(2026, 12, 22, 10, 1, 0, 0, time.UTC)
	j.Status, j.FinishedAt, j.ErrorCode, j.Error = pull.StatusFailed, &done, "not_found", "manifest unknown"
	e := newPullEnv(t, &fakePulls{job: j})
	tok := e.adminToken(t)
	rec := e.do(http.MethodGet, "/api/pulls/"+pullID, "", withCookie(tok))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"error":{"code":"not_found","message":"manifest unknown"}`) {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	for _, id := range []string{"01900000-0000-7000-8000-000000000999", "nope"} {
		if rec := e.do(http.MethodGet, "/api/pulls/"+id, "", withCookie(tok)); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", id, rec.Code)
		}
	}
}

func TestPullsGet_Succeeded(t *testing.T) {
	j := runningPull()
	done := time.Date(2026, 12, 22, 10, 1, 0, 0, time.UTC)
	j.Status, j.FinishedAt, j.ImageID, j.Size, j.ScanID = pull.StatusSucceeded, &done, "sha256:abc", 187, "01900000-0000-7000-8000-000000000555"
	e := newPullEnv(t, &fakePulls{job: j})
	body := e.do(http.MethodGet, "/api/pulls/"+pullID, "", withCookie(e.adminToken(t))).Body.String()
	for _, want := range []string{`"status":"succeeded"`, `"imageId":"sha256:abc"`, `"scanId":"01900000-0000-7000-8000-000000000555"`, `"size":187`, `"error":null`} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %s: %s", want, body)
		}
	}
}

func TestPullsList(t *testing.T) {
	f := &fakePulls{job: runningPull()}
	e := newPullEnv(t, f)
	tok := e.adminToken(t)
	rec := e.do(http.MethodGet, "/api/pulls?repository=nginx", "", withCookie(tok))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pulls":[{"id":"`+pullID) {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	rec = e.do(http.MethodGet, "/api/pulls?repository=redis", "", withCookie(tok))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pulls":[]`) {
		t.Fatalf("empty list: %d %s", rec.Code, rec.Body)
	}
	for _, q := range []string{"", "?repository=", "?repository=Nginx"} {
		if rec := e.do(http.MethodGet, "/api/pulls"+q, "", withCookie(tok)); rec.Code != http.StatusBadRequest {
			t.Errorf("GET /api/pulls%s = %d, want 400", q, rec.Code)
		}
	}
}

func TestPulls_SignedOut(t *testing.T) {
	e := newPullEnv(t, &fakePulls{})
	for _, req := range [][2]string{{http.MethodPost, "/api/pulls"}, {http.MethodGet, "/api/pulls?repository=nginx"}, {http.MethodGet, "/api/pulls/" + pullID}} {
		if rec := e.do(req[0], req[1], `{"ref":"nginx:1"}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s = %d, want 401", req[0], req[1], rec.Code)
		}
	}
}
