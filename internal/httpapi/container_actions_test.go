package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/activity"
	"github.com/minhducnguyen189/dctri/internal/engine"
)

const ctrHex = "1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988"

var webRef = engine.ContainerRef{ID: ctrHex, Name: "web", State: "running"}

// activityRow is one activity table row, as the tests compare it.
type activityRow struct {
	UserID                                                  sql.NullString
	Username, Action, TargetID, TargetName, Result, Message string
}

func newActionServer(t *testing.T, rt fakeRuntime, self string) *authEnv {
	t.Helper()
	return newAuthServerDeps(t, rt, func(d *Deps) {
		d.Activity = &activity.Store{DB: d.DB, Now: d.Now}
		d.SelfContainerID = self
	})
}

func (e *authEnv) activity(t *testing.T) []activityRow {
	t.Helper()
	rows, err := e.conn.Query(`SELECT user_id, username, action, target_id, target_name, result, message FROM activity ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []activityRow
	for rows.Next() {
		var a activityRow
		if err := rows.Scan(&a.UserID, &a.Username, &a.Action, &a.TargetID, &a.TargetName, &a.Result, &a.Message); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

func actionRequest(action string) (method, path string) {
	if action == "remove" {
		return http.MethodDelete, "/api/containers/" + ctrHex
	}
	return http.MethodPost, "/api/containers/" + ctrHex + "/" + action
}

// AC 1, 2, 3: each route calls its engine method and answers 204; AC 6:
// one ok row per action with the user, container and result.
func TestContainerAction_Success(t *testing.T) {
	for _, action := range []string{"start", "stop", "restart", "remove"} {
		t.Run(action, func(t *testing.T) {
			var calls []string
			e := newActionServer(t, fakeRuntime{info: dockerInfo, actRef: webRef, actCalls: &calls}, "")
			method, path := actionRequest(action)
			rec := e.do(method, path, "", withCookie(e.adminToken(t)))
			if rec.Code != http.StatusNoContent {
				t.Fatalf("code = %d %s", rec.Code, rec.Body)
			}
			if want := []string{action + " " + ctrHex}; !reflect.DeepEqual(calls, want) {
				t.Errorf("calls = %v, want %v", calls, want)
			}
			got := e.activity(t)
			if len(got) != 1 {
				t.Fatalf("activity = %+v, want one row", got)
			}
			a := got[0]
			if !a.UserID.Valid || a.Username != adminName || a.Action != "container."+action || a.TargetID != ctrHex ||
				a.TargetName != "web" || a.Result != "ok" || a.Message != "" {
				t.Errorf("activity = %+v", a)
			}
		})
	}
}

// AC 4 and the design's Responses table: status, body and the recorded row.
func TestContainerAction_StatusMapping(t *testing.T) {
	for _, c := range []struct {
		name       string
		err        error
		ref        engine.ContainerRef
		code       int
		body       string
		targetName string
		message    string
	}{
		{"not found", fmt.Errorf("%w: gone", engine.ErrContainerNotFound), engine.ContainerRef{}, 404, `{"error":"container_not_found"}`, "", "not found"},
		{"running", engine.ErrContainerRunning, webRef, 409, `{"error":"container_running"}`, "web", "refused: container is running"},
		{"engine error", &engine.ActionError{Message: "port is already allocated"}, webRef, 422,
			`{"error":"runtime_error","message":"port is already allocated"}`, "web", "port is already allocated"},
		{"unavailable", fmt.Errorf("%w: socket gone", engine.ErrUnavailable), engine.ContainerRef{}, 503, `{"error":"runtime_unavailable"}`, "", "runtime unavailable"},
		{"other", errors.New("boom"), webRef, 500, `{"error":"internal"}`, "web", "internal error"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newActionServer(t, fakeRuntime{info: dockerInfo, actRef: c.ref, actErr: c.err}, "")
			rec := e.do(http.MethodPost, "/api/containers/"+ctrHex+"/start", "", withCookie(e.adminToken(t)))
			if rec.Code != c.code || strings.TrimSpace(rec.Body.String()) != c.body {
				t.Fatalf("got %d %s, want %d %s", rec.Code, rec.Body, c.code, c.body)
			}
			got := e.activity(t)
			if len(got) != 1 || got[0].Result != "error" || got[0].TargetName != c.targetName || got[0].Message != c.message {
				t.Errorf("activity = %+v", got)
			}
		})
	}
}

func TestContainerAction_BadID404NoActivity(t *testing.T) {
	var calls []string
	e := newActionServer(t, fakeRuntime{info: dockerInfo, actCalls: &calls}, "")
	for _, id := range []string{"web", strings.ToUpper(ctrHex), ctrHex[:12]} {
		rec := e.do(http.MethodPost, "/api/containers/"+id+"/stop", "", withCookie(e.adminToken(t)))
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "container_not_found") {
			t.Errorf("%s: got %d %s", id, rec.Code, rec.Body)
		}
	}
	if len(calls) != 0 || len(e.activity(t)) != 0 {
		t.Fatalf("calls = %v activity = %v, want none", calls, e.activity(t))
	}
}

// AC 5: the API refuses dctri's own container, whatever the UI shows.
func TestContainerAction_SelfRefused(t *testing.T) {
	var calls []string
	e := newActionServer(t, fakeRuntime{info: dockerInfo, actCalls: &calls}, ctrHex[:12])
	for _, action := range []string{"stop", "restart", "remove"} {
		method, path := actionRequest(action)
		rec := e.do(method, path, "", withCookie(e.adminToken(t)))
		if rec.Code != http.StatusConflict || strings.TrimSpace(rec.Body.String()) != `{"error":"self_container"}` {
			t.Errorf("%s: got %d %s", action, rec.Code, rec.Body)
		}
	}
	if len(calls) != 0 {
		t.Fatalf("engine calls = %v, want none", calls)
	}
	rows := e.activity(t)
	if len(rows) != 3 || rows[0].Message != "refused: dctri container" || rows[0].Result != "error" {
		t.Errorf("activity = %+v", rows)
	}
}

// Any signed-in user, not just admins.
func TestContainerAction_RegularUser(t *testing.T) {
	e := newActionServer(t, fakeRuntime{info: dockerInfo, actRef: webRef}, "")
	token := e.createUser(t, "bob")
	e.clearFlag(t, "bob")
	rec := e.do(http.MethodPost, "/api/containers/"+ctrHex+"/stop", "", withCookie(token))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	if rows := e.activity(t); len(rows) != 1 || rows[0].Username != "bob" {
		t.Errorf("activity = %+v", rows)
	}
}

func TestContainerAction_RequiresSession(t *testing.T) {
	var calls []string
	e := newActionServer(t, fakeRuntime{info: dockerInfo, actCalls: &calls}, "")
	rec := e.do(http.MethodPost, "/api/containers/"+ctrHex+"/stop", "")
	if rec.Code != http.StatusUnauthorized || len(calls) != 0 {
		t.Fatalf("code = %d calls = %v", rec.Code, calls)
	}
}

func TestContainerAction_CrossOriginRejected(t *testing.T) {
	var calls []string
	e := newActionServer(t, fakeRuntime{info: dockerInfo, actCalls: &calls}, "")
	rec := e.do(http.MethodDelete, "/api/containers/"+ctrHex, "", withCookie(e.adminToken(t)),
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") })
	if rec.Code != http.StatusForbidden || len(calls) != 0 {
		t.Fatalf("code = %d calls = %v", rec.Code, calls)
	}
}

type failingRecorder struct{ calls int }

func (f *failingRecorder) Record(context.Context, activity.Entry) error {
	f.calls++
	return errors.New("disk full")
}

func TestContainerAction_ActivityWriteFailureStillReturns204(t *testing.T) {
	rec := &failingRecorder{}
	e := newAuthServerDeps(t, fakeRuntime{info: dockerInfo, actRef: webRef}, func(d *Deps) { d.Activity = rec })
	res := e.do(http.MethodPost, "/api/containers/"+ctrHex+"/restart", "", withCookie(e.adminToken(t)))
	if res.Code != http.StatusNoContent || rec.calls != 1 {
		t.Fatalf("code = %d record calls = %d", res.Code, rec.calls)
	}
}

// AC 5: the list marks dctri's own row.
func TestListContainers_MarksSelf(t *testing.T) {
	ctrs := []engine.Container{{ID: ctrHex, Name: "dctri", State: "running"}, {ID: "c3", Name: "web", State: "running"}}
	e := newActionServer(t, fakeRuntime{info: dockerInfo, containers: ctrs}, ctrHex[:12])
	rec := e.do(http.MethodGet, "/api/containers", "", withCookie(e.adminToken(t)))
	var body ContainersBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Containers) != 2 || !body.Containers[0].Self || body.Containers[1].Self {
		t.Fatalf("containers = %+v", body.Containers)
	}
}

// Story 021: nothing touches a container while it is being upgraded.
func TestContainerAction_UpgradeInProgress(t *testing.T) {
	var calls []string
	e := newAuthServerDeps(t, fakeRuntime{info: dockerInfo, actRef: webRef, actCalls: &calls}, func(d *Deps) {
		d.Activity, d.Upgrades = &activity.Store{DB: d.DB, Now: d.Now}, &fakeUpgrades{busy: true}
	})
	for _, action := range []string{"start", "stop", "restart", "remove"} {
		method, path := actionRequest(action)
		rec := e.do(method, path, "", withCookie(e.adminToken(t)))
		if rec.Code != http.StatusConflict || strings.TrimSpace(rec.Body.String()) != `{"error":"upgrade_in_progress"}` {
			t.Errorf("%s: got %d %s", action, rec.Code, rec.Body)
		}
	}
	if len(calls) != 0 {
		t.Errorf("engine calls = %v, want none", calls)
	}
	if rows := e.activity(t); len(rows) != 4 || rows[0].Message != "refused: upgrade in progress" {
		t.Errorf("activity = %+v", rows)
	}
}
