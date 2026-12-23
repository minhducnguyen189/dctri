package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/scan"
	"github.com/minhducnguyen189/dctri/internal/upgrade"
)

const upgradeID = "01900000-0000-7000-8000-000000000888"

var upgradeImage = "sha256:" + strings.Repeat("2", 64)

// fakeUpgrades returns canned answers and records Start requests.
type fakeUpgrades struct {
	opts    upgrade.Options
	up      upgrade.Upgrade
	err     error
	busy    bool
	started []upgrade.Request
}

func (f *fakeUpgrades) Options(context.Context, string) (upgrade.Options, error) {
	return f.opts, f.err
}

func (f *fakeUpgrades) Start(_ context.Context, r upgrade.Request) (upgrade.Upgrade, error) {
	f.started = append(f.started, r)
	return f.up, f.err
}

func (f *fakeUpgrades) List(context.Context) ([]upgrade.Upgrade, error) {
	if f.up.ID == "" {
		return nil, f.err
	}
	return []upgrade.Upgrade{f.up}, f.err
}

func (f *fakeUpgrades) Get(_ context.Context, id string) (upgrade.Upgrade, error) {
	if id != f.up.ID {
		return upgrade.Upgrade{}, upgrade.ErrNotFound
	}
	return f.up, f.err
}

func (f *fakeUpgrades) Busy(context.Context, string) (bool, error) { return f.busy, f.err }

func newUpgradeServer(t *testing.T, f *fakeUpgrades, self string) *authEnv {
	t.Helper()
	return newAuthServerDeps(t, fakeRuntime{info: dockerInfo}, func(d *Deps) {
		d.Upgrades, d.SelfContainerID, d.Activity = f, self, &activity.Store{DB: d.DB, Now: d.Now}
	})
}

func runningUpgrade() upgrade.Upgrade {
	alice := "alice"
	return upgrade.Upgrade{
		ID: upgradeID, ContainerName: "web", OldContainerID: ctrHex, OldImageRef: "nginx:1.25.3", NewImageRef: "docker.io/library/nginx:1.27.3",
		Status: upgrade.StatusRunning, Step: upgrade.StepWaiting, HasHealth: true, Username: &alice,
		StartedAt: time.Date(2026, 12, 23, 14, 2, 0, 0, time.UTC),
	}
}

const (
	optionsPath = "/api/containers/" + ctrHex + "/upgrade-options"
	upgradePath = "/api/containers/" + ctrHex + "/upgrade"
)

var upgradeBody = `{"ref":"nginx:1.27.3","imageId":"` + upgradeImage + `"}`

func wantBody(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("body lacks %s: %s", want, got)
		}
	}
}

func TestUpgradeOptions_OK(t *testing.T) {
	f := &fakeUpgrades{opts: upgrade.Options{
		UpgradeSource: engine.UpgradeSource{
			Container: webRef, ConfigRef: "docker.io/library/nginx:1.25.3", Label: "nginx:1.25.3", Repository: "nginx", ImageID: "sha256:old", ImageExists: true,
			ComposeProject: "blog",
			Options: []engine.UpgradeOption{
				{Ref: "nginx:1.27.3", Label: "nginx:1.27.3", ImageID: upgradeImage, Created: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC), ReadyWithin: 130 * time.Second},
				{Ref: "nginx:1.24.0", Label: "nginx:1.24.0", ImageID: "sha256:older", Older: true, ReadyWithin: time.Minute},
			},
		},
		Scans: []*upgrade.OptionScan{{Fixes: scan.Counts{Critical: 3, High: 16, Low: 9}}, nil},
	}}
	e := newUpgradeServer(t, f, "")
	rec := e.do(http.MethodGet, optionsPath, "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	wantBody(t, rec.Body.String(), `"containerName":"web"`, `"currentLabel":"nginx:1.25.3"`, `"repository":"nginx"`, `"imageExists":true`,
		`"composeProject":"blog"`, `"inPod":false`, `"blocked":null`, `"created":"2026-12-02T10:00:00Z"`, `"readyWithinSeconds":130`,
		`"fixes":{"critical":3,"high":16},"adds":{"critical":0,"high":0}`, `"older":true`, `"created":null`, `"fixes":null,"adds":null`)
}

func TestUpgradeOptions_Blocked(t *testing.T) {
	f := &fakeUpgrades{opts: upgrade.Options{UpgradeSource: engine.UpgradeSource{
		Container: webRef, Blocked: &engine.BlockedError{Code: "old_exists", Detail: "web-dctri-old"},
	}}}
	e := newUpgradeServer(t, f, "")
	rec := e.do(http.MethodGet, optionsPath, "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	wantBody(t, rec.Body.String(), `"blocked":{"code":"old_exists","detail":"web-dctri-old"}`, `"options":[]`)
}

func TestUpgrade_Errors(t *testing.T) {
	for name, tc := range map[string]struct {
		err       error
		code      int
		body, act string
	}{
		"not found":   {fmt.Errorf("%w: gone", engine.ErrContainerNotFound), 404, `{"error":"container_not_found"}`, "not found"},
		"not running": {engine.ErrNotRunning, 409, `{"error":"container_not_running"}`, "refused: container is not running"},
		"busy":        {upgrade.ErrBusy, 409, `{"error":"upgrade_in_progress"}`, "refused: upgrade in progress"},
		"changed":     {fmt.Errorf("%w: nginx:1", engine.ErrImageChanged), 409, `{"error":"image_changed"}`, "refused: the image changed"},
		"blocked": {&engine.BlockedError{Code: "shared_network", Detail: "vpn"}, 409,
			`{"error":"upgrade_blocked","code":"shared_network","detail":"vpn"}`, "refused: shared_network"},
		"engine":      {&engine.ActionError{Message: "boom"}, 422, `{"error":"runtime_error","message":"boom"}`, "boom"},
		"unavailable": {fmt.Errorf("%w: gone", engine.ErrUnavailable), 503, `{"error":"runtime_unavailable"}`, "runtime unavailable"},
		"other":       {errors.New("disk"), 500, `{"error":"internal"}`, "internal error"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newUpgradeServer(t, &fakeUpgrades{err: tc.err, up: upgrade.Upgrade{ContainerName: "web"}}, "")
			tok := e.adminToken(t)
			for _, req := range [][3]string{{http.MethodGet, optionsPath, ""}, {http.MethodPost, upgradePath, upgradeBody}} {
				rec := e.do(req[0], req[1], req[2], withCookie(tok))
				if rec.Code != tc.code || strings.TrimSpace(rec.Body.String()) != tc.body {
					t.Errorf("%s: %d %s, want %d %s", req[0], rec.Code, rec.Body, tc.code, tc.body)
				}
			}
			// Only the refused start is recorded, not the options read.
			got := e.activity(t)
			if len(got) != 1 || got[0].Action != "container.upgrade" || got[0].Result != "error" || got[0].TargetName != "web" ||
				got[0].TargetID != ctrHex || got[0].Message != tc.act {
				t.Errorf("activity = %+v, want one row %q", got, tc.act)
			}
		})
	}
}

func TestUpgradeStart_Accepted(t *testing.T) {
	f := &fakeUpgrades{up: runningUpgrade()}
	e := newUpgradeServer(t, f, "")
	rec := e.do(http.MethodPost, upgradePath, upgradeBody, withCookie(e.adminToken(t)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	wantBody(t, rec.Body.String(), `"id":"`+upgradeID+`"`, `"oldImage":"nginx:1.25.3"`, `"newImage":"nginx:1.27.3"`, `"status":"running"`,
		`"step":"waiting"`, `"hasHealth":true`, `"scanId":null`, `"triggeredBy":"alice"`, `"startedAt":"2026-12-23T14:02:00Z"`, `"finishedAt":null`)
	if len(f.started) != 1 || f.started[0].ContainerID != ctrHex || f.started[0].Ref != "nginx:1.27.3" || f.started[0].ImageID != upgradeImage ||
		f.started[0].UserID == "" || f.started[0].Username != adminName {
		t.Fatalf("started = %+v", f.started)
	}
	if got := e.activity(t); len(got) != 0 {
		t.Errorf("activity = %+v, want none until it ends", got)
	}
}

func TestUpgradeStart_BadRequest(t *testing.T) {
	f := &fakeUpgrades{}
	e := newUpgradeServer(t, f, "")
	tok := e.adminToken(t)
	for body, field := range map[string]string{
		`{"ref":"nginx","imageId":"` + upgradeImage + `"}`:        "ref",
		`{"ref":"nginx:1 --rm","imageId":"` + upgradeImage + `"}`: "ref",
		`{"ref":"nginx:1.27.3","imageId":"nginx"}`:                "imageId",
	} {
		rec := e.do(http.MethodPost, upgradePath, body, withCookie(tok))
		if rec.Code != http.StatusBadRequest || strings.TrimSpace(rec.Body.String()) != `{"error":"invalid_request","field":"`+field+`"}` {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	for _, path := range []string{"/api/containers/web/upgrade", "/api/containers/web/upgrade-options"} {
		method := map[bool]string{true: http.MethodPost, false: http.MethodGet}[strings.HasSuffix(path, "upgrade")]
		if rec := e.do(method, path, upgradeBody, withCookie(tok)); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, rec.Code)
		}
	}
	if len(f.started) != 0 {
		t.Errorf("started = %+v, want none", f.started)
	}
}

// AC 6: dctri can't upgrade its own container, whatever the UI shows.
func TestUpgrade_SelfRefused(t *testing.T) {
	f := &fakeUpgrades{up: runningUpgrade()}
	e := newUpgradeServer(t, f, ctrHex[:12])
	tok := e.adminToken(t)
	for _, req := range [][2]string{{http.MethodGet, optionsPath}, {http.MethodPost, upgradePath}} {
		rec := e.do(req[0], req[1], upgradeBody, withCookie(tok))
		if rec.Code != http.StatusConflict || strings.TrimSpace(rec.Body.String()) != `{"error":"self_container"}` {
			t.Errorf("%s: %d %s", req[0], rec.Code, rec.Body)
		}
	}
	if len(f.started) != 0 {
		t.Error("the upgrade was started")
	}
}

func TestUpgrades_ListAndGet(t *testing.T) {
	u := runningUpgrade()
	done := u.StartedAt.Add(time.Minute)
	// The user was deleted: triggeredBy is null (AC 7).
	u.Status, u.FinishedAt, u.Username = upgrade.StatusRollbackFailed, &done, nil
	u.Error, u.RollbackError, u.LogTail, u.HasLog, u.NewContainerLeft = "exited", "port", "boom", true, true
	e := newUpgradeServer(t, &fakeUpgrades{up: u}, "")
	tok := e.adminToken(t)
	rec := e.do(http.MethodGet, "/api/upgrades", "", withCookie(tok))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "logTail") {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	wantBody(t, rec.Body.String(), `{"upgrades":[{"id":"`+upgradeID, `"triggeredBy":null`, `"hasLog":true`, `"newContainerLeft":true`, `"rollbackError":"port"`)
	rec = e.do(http.MethodGet, "/api/upgrades/"+upgradeID, "", withCookie(tok))
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	wantBody(t, rec.Body.String(), `"logTail":"boom"`, `"finishedAt":"2026-12-23T14:03:00Z"`)
	for _, id := range []string{"nope", pullID} {
		if rec := e.do(http.MethodGet, "/api/upgrades/"+id, "", withCookie(tok)); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"not_found"`) {
			t.Errorf("get %s: %d %s", id, rec.Code, rec.Body)
		}
	}

	e = newUpgradeServer(t, &fakeUpgrades{}, "")
	if rec := e.do(http.MethodGet, "/api/upgrades", "", withCookie(e.adminToken(t))); strings.TrimSpace(rec.Body.String()) != `{"upgrades":[]}` {
		t.Errorf("empty list = %s", rec.Body)
	}
	e = newUpgradeServer(t, &fakeUpgrades{err: errors.New("disk")}, "")
	if rec := e.do(http.MethodGet, "/api/upgrades", "", withCookie(e.adminToken(t))); rec.Code != http.StatusInternalServerError {
		t.Errorf("broken list: %d", rec.Code)
	}
}

func TestUpgrades_SessionAndSameOrigin(t *testing.T) {
	f := &fakeUpgrades{up: runningUpgrade()}
	e := newUpgradeServer(t, f, "")
	for _, req := range [][2]string{{http.MethodGet, optionsPath}, {http.MethodPost, upgradePath}, {http.MethodGet, "/api/upgrades"}, {http.MethodGet, "/api/upgrades/" + upgradeID}} {
		if rec := e.do(req[0], req[1], upgradeBody); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s signed out: %d, want 401", req[0], req[1], rec.Code)
		}
	}
	rec := e.do(http.MethodPost, upgradePath, upgradeBody, withCookie(e.adminToken(t)), func(r *http.Request) { r.Header.Set("Origin", "http://evil.test") })
	if rec.Code != http.StatusForbidden || len(f.started) != 0 {
		t.Errorf("cross-origin: %d, started %+v", rec.Code, f.started)
	}
}
