package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/minhducnguyen189/dctri/internal/schedule"
)

const (
	dailyBody = `{"name":"nightly","frequency":"daily","time":"02:00","weekday":null,"cron":"","scope":"all","repositories":[],"enabled":true}`
	noID      = "01900000-0000-7000-8000-000000000001"
)

// newScheduleServer runs schedules in Berlin, at 2026-12-08 10:00 there.
func newScheduleServer(t *testing.T) (*authEnv, func(*http.Request)) {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	e := newAuthServerDeps(t, fakeRuntime{info: dockerInfo}, func(d *Deps) {
		d.Schedules = schedule.New(d.DB, loc, func() time.Time { return time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC) })
	})
	return e, withCookie(e.adminToken(t))
}

func createSchedule(t *testing.T, e *authEnv, admin func(*http.Request), body string) scheduleJSON {
	t.Helper()
	rec := e.do(http.MethodPost, "/api/schedules", body, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	return decodeSchedule(t, rec.Body.Bytes())
}

func decodeSchedule(t *testing.T, b []byte) scheduleJSON {
	t.Helper()
	var body struct{ Schedule scheduleJSON }
	if err := json.Unmarshal(b, &body); err != nil {
		t.Fatal(err)
	}
	return body.Schedule
}

func TestSchedules_AdminOnly(t *testing.T) {
	e, _ := newScheduleServer(t)
	alice := withCookie(e.createUser(t, "alice"))
	e.clearFlag(t, "alice")
	for _, rt := range [][3]string{
		{http.MethodGet, "/api/schedules", ""},
		{http.MethodPost, "/api/schedules", dailyBody},
		{http.MethodPut, "/api/schedules/" + noID, dailyBody},
		{http.MethodDelete, "/api/schedules/" + noID, ""},
	} {
		if rec := e.do(rt[0], rt[1], rt[2]); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s signed out = %d", rt[0], rec.Code)
		}
		if rec := e.do(rt[0], rt[1], rt[2], alice); rec.Code != http.StatusForbidden || errorCode(t, rec) != "forbidden" {
			t.Errorf("%s as alice = %d %s", rt[0], rec.Code, rec.Body)
		}
	}
	if n := rows(t, e.conn, "schedules"); n != 0 {
		t.Fatalf("schedules = %d", n)
	}
}

// AC 1, AC 3
func TestSchedules_CreateAndList(t *testing.T) {
	e, admin := newScheduleServer(t)
	rec := e.do(http.MethodGet, "/api/schedules", "", admin)
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != `{"timezone":"Europe/Berlin","schedules":[]}` {
		t.Fatalf("empty list = %d %s", rec.Code, got)
	}
	s := createSchedule(t, e, admin, dailyBody)
	if _, err := e.conn.Exec(`UPDATE schedules SET last_run_at = '2026-12-08T01:00:00.000Z', last_run_error = 'internal'`); err != nil {
		t.Fatal(err)
	}
	for i, status := range []string{"succeeded", "succeeded", "failed", "queued"} {
		scanID := fmt.Sprintf("01900000-0000-7000-8000-00000000010%d", i)
		if _, err := e.conn.Exec(`INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at)
			VALUES (?, ?, 'nginx:1', ?, 'schedule', '2026-12-08T01:00:00.000Z')`, scanID, fmt.Sprint("sha256:", i), status); err != nil {
			t.Fatal(err)
		}
		if _, err := e.conn.Exec(`INSERT INTO schedule_run_scans (id, schedule_id, scan_id) VALUES (?, ?, ?)`, scanID, s.ID, scanID); err != nil {
			t.Fatal(err)
		}
	}
	want := `{"timezone":"Europe/Berlin","schedules":[{"id":"` + s.ID + `","name":"nightly","frequency":"daily","time":"02:00",` +
		`"weekday":null,"cron":"","scope":"all","repositories":[],"enabled":true,"nextRun":"2026-12-09T02:00:00+01:00",` +
		`"lastRun":{"at":"2026-12-08T02:00:00+01:00","succeeded":2,"failed":1,"pending":1,"error":"internal"}}]}`
	if got := strings.TrimSpace(e.do(http.MethodGet, "/api/schedules", "", admin).Body.String()); got != want {
		t.Fatalf("list = %s\nwant   %s", got, want)
	}
}

// AC 2
func TestSchedules_InvalidCronIsNotSaved(t *testing.T) {
	e, admin := newScheduleServer(t)
	bad := `{"name":"custom","frequency":"cron","time":"","weekday":null,"cron":"0 25 * * *","scope":"all","repositories":[],"enabled":true}`
	rec := e.do(http.MethodPost, "/api/schedules", bad, admin)
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "validation" ||
		fieldError(t, rec.Body.Bytes(), "cron") != "Invalid cron expression: hour must be 0–23" {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	if n := rows(t, e.conn, "schedules"); n != 0 {
		t.Fatalf("schedules = %d, want 0", n)
	}
	s := createSchedule(t, e, admin, dailyBody)
	if rec := e.do(http.MethodPut, "/api/schedules/"+s.ID, bad, admin); rec.Code != http.StatusBadRequest {
		t.Fatalf("update = %d %s", rec.Code, rec.Body)
	}
	if got := e.do(http.MethodGet, "/api/schedules", "", admin).Body.String(); !strings.Contains(got, `"name":"nightly"`) {
		t.Fatalf("a refused update changed the schedule: %s", got)
	}
}

func TestSchedules_NameTaken(t *testing.T) {
	e, admin := newScheduleServer(t)
	createSchedule(t, e, admin, dailyBody)
	rec := e.do(http.MethodPost, "/api/schedules", strings.Replace(dailyBody, "nightly", "Nightly", 1), admin)
	if rec.Code != http.StatusConflict || errorCode(t, rec) != "name_taken" ||
		fieldError(t, rec.Body.Bytes(), "name") != "A schedule with this name already exists" {
		t.Fatalf("duplicate = %d %s", rec.Code, rec.Body)
	}
}

// AC 4
func TestSchedules_Update(t *testing.T) {
	e, admin := newScheduleServer(t)
	s := createSchedule(t, e, admin, dailyBody)
	rec := e.do(http.MethodPut, "/api/schedules/"+s.ID, strings.Replace(dailyBody, "02:00", "11:15", 1), admin)
	if up := decodeSchedule(t, rec.Body.Bytes()); rec.Code != http.StatusOK || up.NextRun == nil || *up.NextRun != "2026-12-08T11:15:00+01:00" {
		t.Fatalf("edit = %d %s", rec.Code, rec.Body)
	}
	rec = e.do(http.MethodPut, "/api/schedules/"+s.ID, strings.Replace(dailyBody, `"enabled":true`, `"enabled":false`, 1), admin)
	if up := decodeSchedule(t, rec.Body.Bytes()); rec.Code != http.StatusOK || up.NextRun != nil || up.Enabled {
		t.Fatalf("disable = %d %s", rec.Code, rec.Body)
	}
}

// AC 5
func TestSchedules_DeleteAndNotFound(t *testing.T) {
	e, admin := newScheduleServer(t)
	s := createSchedule(t, e, admin, dailyBody)
	if rec := e.do(http.MethodDelete, "/api/schedules/"+s.ID, "", admin); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	for _, id := range []string{s.ID, noID, "7"} {
		if rec := e.do(http.MethodDelete, "/api/schedules/"+id, "", admin); rec.Code != http.StatusNotFound || errorCode(t, rec) != "not_found" {
			t.Errorf("delete %s = %d", id, rec.Code)
		}
		if rec := e.do(http.MethodPut, "/api/schedules/"+id, dailyBody, admin); rec.Code != http.StatusNotFound {
			t.Errorf("update %s = %d", id, rec.Code)
		}
	}
}

type brokenSchedules struct{ Schedules }

var errBroken = errors.New("disk on fire")

func (brokenSchedules) List(context.Context) ([]schedule.Schedule, error) { return nil, errBroken }
func (brokenSchedules) Create(context.Context, schedule.Input) (schedule.Schedule, error) {
	return schedule.Schedule{}, errBroken
}
func (brokenSchedules) Delete(context.Context, string) (string, error) { return "", errBroken }

func TestSchedules_InternalErrorsHideTheCause(t *testing.T) {
	e := newAuthServerDeps(t, fakeRuntime{info: dockerInfo}, func(d *Deps) { d.Schedules = brokenSchedules{} })
	admin := withCookie(e.adminToken(t))
	for _, rt := range [][3]string{
		{http.MethodGet, "/api/schedules", ""},
		{http.MethodPost, "/api/schedules", dailyBody},
		{http.MethodDelete, "/api/schedules/" + noID, ""},
	} {
		rec := e.do(rt[0], rt[1], rt[2], admin)
		if rec.Code != http.StatusInternalServerError || errorCode(t, rec) != "internal" || strings.Contains(rec.Body.String(), "fire") {
			t.Errorf("%s = %d %s", rt[0], rec.Code, rec.Body)
		}
	}
}
