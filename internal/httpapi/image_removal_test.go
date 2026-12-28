package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/evaluate"
	"github.com/minhducnguyen189/dctri/internal/pull"
	"github.com/minhducnguyen189/dctri/internal/scan"
	"github.com/minhducnguyen189/dctri/internal/upgrade"
)

const imgHex = "a8758716bb6aa4d90071160d27028fe4eaee7ce8166221a97d30440c8eac2be6"

var nginxDetail = engine.ImageDetail{ID: "sha256:" + imgHex, Tags: []engine.ImageTag{{Repository: "nginx", Tag: "1.25.3"}}}

func TestImageRemove_Success(t *testing.T) {
	var calls []string
	e := newActionServer(t, fakeRuntime{info: dockerInfo, detail: nginxDetail, imageCalls: &calls}, "")
	rec := e.do(http.MethodDelete, "/api/images/"+imgHex, "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	if want := []string{"remove " + imgHex}; !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %v, want %v", calls, want)
	}
	a := e.activity(t)
	if len(a) != 1 || a[0].Action != "image.remove" || a[0].TargetID != "sha256:"+imgHex || a[0].TargetName != "nginx:1.25.3" ||
		a[0].Username != adminName || a[0].Result != "ok" {
		t.Errorf("activity = %+v", a)
	}
}

func TestImageRemoval_StatusMapping(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		code int
		body string
	}{
		{"not found", engine.ErrImageNotFound, 404, `{"error":"not_found"}`},
		{"in use", engine.ErrImageInUse, 409, `{"error":"image_in_use"}`},
		{"engine error", &engine.ActionError{Message: "has child images"}, 422, `{"error":"runtime_error","message":"has child images"}`},
		{"unavailable", fmt.Errorf("%w: gone", engine.ErrUnavailable), 503, `{"error":"runtime_unavailable"}`},
		{"other", errors.New("boom"), 500, `{"error":"internal"}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newActionServer(t, fakeRuntime{info: dockerInfo, detail: nginxDetail, removeErr: c.err, pruneErr: c.err}, "")
			token := withCookie(e.adminToken(t))
			for _, req := range [][2]string{{http.MethodDelete, "/api/images/" + imgHex}, {http.MethodPost, "/api/images/prune"}} {
				rec := e.do(req[0], req[1], "", token)
				if rec.Code != c.code || strings.TrimSpace(rec.Body.String()) != c.body {
					t.Errorf("%v: got %d %s, want %d %s", req, rec.Code, rec.Body, c.code, c.body)
				}
			}
			if a := e.activity(t); len(a) != 2 || a[0].Result != "error" || a[1].Result != "error" {
				t.Errorf("activity = %+v", a)
			}
		})
	}
}

// The engine can't know what dctri is working with, so dctri refuses.
func TestImageRemoval_RefusedWhileDctriUsesIt(t *testing.T) {
	id := "sha256:" + imgHex
	other := "sha256:" + strings.Repeat("0", 64)
	for _, c := range []struct {
		name       string
		adjust     func(*Deps)
		wantRemove int
	}{
		{"scan", func(d *Deps) { mustEnqueue(t, d, id) }, 409},
		{"scan of another image", func(d *Deps) { mustEnqueue(t, d, other) }, 204},
		{"pull of its tag", func(d *Deps) { d.Pulls = &fakePulls{job: pull.Job{Ref: "nginx:1.25.3", Status: pull.StatusRunning}} }, 409},
		{"evaluation", func(d *Deps) { d.Evaluations = &fakeEvaluations{active: []evaluate.Evaluation{{ImageID: id}}} }, 409},
		{"evaluation candidate", func(d *Deps) {
			d.Evaluations = &fakeEvaluations{active: []evaluate.Evaluation{{ImageID: other, CandidateImageID: &id}}}
		}, 409},
		{"upgrade", func(d *Deps) {
			d.Upgrades = &fakeUpgrades{up: upgrade.Upgrade{ID: "u1", NewImageID: id, Status: upgrade.StatusRunning}}
		}, 409},
	} {
		t.Run(c.name, func(t *testing.T) {
			var calls []string
			e := newAuthServerDeps(t, fakeRuntime{info: dockerInfo, detail: nginxDetail, imageCalls: &calls}, func(d *Deps) {
				d.Activity = &activity.Store{DB: d.DB, Now: d.Now}
				c.adjust(d)
			})
			token := withCookie(e.adminToken(t))
			if rec := e.do(http.MethodPost, "/api/images/prune", "", token); rec.Code != 409 || errorCode(t, rec) != "images_busy" {
				t.Errorf("prune = %d %s, want 409 images_busy", rec.Code, rec.Body)
			}
			if len(calls) != 0 {
				t.Errorf("engine calls = %v, want none", calls)
			}
			if rec := e.do(http.MethodDelete, "/api/images/"+imgHex, "", token); rec.Code != c.wantRemove {
				t.Errorf("remove = %d %s, want %d", rec.Code, rec.Body, c.wantRemove)
			}
		})
	}
}

func mustEnqueue(t *testing.T, d *Deps, imageID string) {
	t.Helper()
	var admin string
	if err := d.DB.QueryRow(`SELECT id FROM users`).Scan(&admin); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Scans.Enqueue(context.Background(), scan.Request{ImageID: imageID, ImageRef: "x:1", Trigger: scan.TriggerUser, UserID: &admin}); err != nil {
		t.Fatal(err)
	}
}

func TestImagePrune_Success(t *testing.T) {
	e := newActionServer(t, fakeRuntime{info: dockerInfo, pruned: engine.PruneResult{Removed: 12, Reclaimed: 3_400}}, "")
	rec := e.do(http.MethodPost, "/api/images/prune", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"removed":12,"reclaimed":3400}` {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if a := e.activity(t); len(a) != 1 || a[0].Action != "image.prune" || a[0].Result != "ok" || a[0].Message != "12 deleted, 3400 bytes reclaimed" {
		t.Errorf("activity = %+v", a)
	}
}

func TestImageRemoval_BadIDAndSignedOut(t *testing.T) {
	var calls []string
	e := newActionServer(t, fakeRuntime{info: dockerInfo, imageCalls: &calls}, "")
	if rec := e.do(http.MethodDelete, "/api/images/nginx", "", withCookie(e.adminToken(t))); rec.Code != 400 {
		t.Errorf("bad id: code = %d", rec.Code)
	}
	for _, req := range [][2]string{{http.MethodDelete, "/api/images/" + imgHex}, {http.MethodPost, "/api/images/prune"}} {
		if rec := e.do(req[0], req[1], ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("signed out %v: code = %d", req, rec.Code)
		}
	}
	if len(calls) != 0 {
		t.Errorf("engine calls = %v, want none", calls)
	}
}
