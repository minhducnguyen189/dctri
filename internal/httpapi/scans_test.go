package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/engine"
	"github.com/minhducnguyen189/dctri/internal/scan"
)

func hexID(d string) string { return "sha256:" + strings.Repeat(d, 64) }

var scanImages = []engine.Image{
	{ID: hexID("a"), Tags: []engine.ImageTag{{Repository: "nginx", Tag: "1.10"}, {Repository: "nginx", Tag: "1.9"}}},
	{ID: hexID("b"), Tags: []engine.ImageTag{{Repository: "redis", Tag: "7.2"}}},
	{ID: hexID("c")}, // untagged
}

func newScanServer(t *testing.T) *authEnv {
	t.Helper()
	return newAuthServerWith(t, fakeRuntime{info: dockerInfo, images: scanImages})
}

func scanBody(ids ...string) string {
	b, _ := json.Marshal(map[string][]string{"imageIds": ids})
	return string(b)
}

type scanJobOut struct {
	ID           string  `json:"id"`
	ImageID      string  `json:"imageId"`
	ImageRef     string  `json:"imageRef"`
	Status       string  `json:"status"`
	Trigger      string  `json:"trigger"`
	TriggeredBy  *string `json:"triggeredBy"`
	ScheduleName *string `json:"scheduleName"`
	QueuedAt     string  `json:"queuedAt"`
	StartedAt    *string `json:"startedAt"`
	FinishedAt   *string `json:"finishedAt"`
	Error        string  `json:"error"`
	Created      bool    `json:"created"`
	Counts       *struct {
		Critical, High, Medium, Low, Unknown int
	} `json:"counts"`
}

type createOut struct {
	Jobs    []scanJobOut `json:"jobs"`
	Missing []string     `json:"missing"`
}

func decodeInto[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return v
}

func (e *authEnv) postScans(t *testing.T, token string, ids ...string) createOut {
	t.Helper()
	rec := e.do(http.MethodPost, "/api/scans", scanBody(ids...), withCookie(token))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/scans = %d %s", rec.Code, rec.Body)
	}
	return decodeInto[createOut](t, rec.Body.Bytes())
}

// finish marks a job finished straight in the database, as the worker would.
func (e *authEnv) finish(t *testing.T, id, status, finishedAt string) {
	t.Helper()
	if _, err := e.conn.Exec(`UPDATE scan_jobs SET status = 'running', started_at = queued_at WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	errMsg := ""
	if status == "failed" {
		errMsg = "boom"
	}
	if _, err := e.conn.Exec(`UPDATE scan_jobs SET status = ?, finished_at = ?, error = ? WHERE id = ?`,
		status, finishedAt, errMsg, id); err != nil {
		t.Fatal(err)
	}
}

func TestScansCreate_EnqueuesOnePerImage(t *testing.T) {
	e := newScanServer(t)
	out := e.postScans(t, e.adminToken(t), hexID("a"), hexID("b"))
	if len(out.Jobs) != 2 || len(out.Missing) != 0 {
		t.Fatalf("out = %+v", out)
	}
	j := out.Jobs[0]
	if j.ImageID != hexID("a") || j.Status != "queued" || j.Trigger != "user" || !j.Created ||
		j.TriggeredBy == nil || *j.TriggeredBy != adminName || j.ScheduleName != nil || j.Counts != nil ||
		j.StartedAt != nil || j.FinishedAt != nil || j.QueuedAt == "" || len(j.ID) != 36 {
		t.Fatalf("job = %+v", j)
	}
	if out.Jobs[1].ImageID != hexID("b") || out.Jobs[1].ImageRef != "redis:7.2" {
		t.Fatalf("second job = %+v", out.Jobs[1])
	}
}

func TestScansCreate_DedupesIDs(t *testing.T) {
	e := newScanServer(t)
	out := e.postScans(t, e.adminToken(t), hexID("a"), hexID("a"), hexID("b"))
	if len(out.Jobs) != 2 {
		t.Fatalf("jobs = %d, want 2", len(out.Jobs))
	}
}

func TestScansCreate_ExistingJob_CreatedFalse(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	first := e.postScans(t, admin, hexID("a"))
	e.createUser(t, "bob")
	e.clearFlag(t, "bob")
	bob := e.login("bob", userPass)
	second := e.postScans(t, sessionCookie(t, bob).Value, hexID("a"))
	j := second.Jobs[0]
	if j.ID != first.Jobs[0].ID || j.Created || j.TriggeredBy == nil || *j.TriggeredBy != adminName {
		t.Fatalf("second = %+v, want admin's existing job with created false", j)
	}
}

func TestScansCreate_Missing(t *testing.T) {
	e := newScanServer(t)
	out := e.postScans(t, e.adminToken(t), hexID("d"), hexID("b"))
	if len(out.Jobs) != 1 || out.Jobs[0].ImageID != hexID("b") || len(out.Missing) != 1 || out.Missing[0] != hexID("d") {
		t.Fatalf("out = %+v", out)
	}
}

func TestScansCreate_RefIsFirstTagNatural(t *testing.T) {
	e := newScanServer(t)
	out := e.postScans(t, e.adminToken(t), hexID("a"))
	if got := out.Jobs[0].ImageRef; got != "nginx:1.9" {
		t.Fatalf("imageRef = %q, want nginx:1.9", got)
	}
}

func TestScansCreate_UntaggedUsesHexID(t *testing.T) {
	e := newScanServer(t)
	out := e.postScans(t, e.adminToken(t), hexID("c"))
	if got := out.Jobs[0].ImageRef; got != "" {
		t.Fatalf("imageRef = %q, want empty (the worker scans by hex id)", got)
	}
}

func TestScansCreate_Validation(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	many := make([]string, 501)
	for i := range many {
		many[i] = "sha256:" + fmt.Sprintf("%064x", i)
	}
	cases := []struct{ name, body, code string }{
		{"empty", scanBody(), "invalid_image_ids"},
		{"missing field", `{}`, "invalid_image_ids"},
		{"too many", scanBody(many...), "invalid_image_ids"},
		{"bad id", scanBody("nginx:latest"), "invalid_image_ids"},
		{"no prefix", scanBody(strings.Repeat("a", 64)), "invalid_image_ids"},
		{"bad json", `{"imageIds":`, "bad_request"},
		{"unknown field", `{"imageIds":[],"all":true}`, "bad_request"},
	}
	for _, tc := range cases {
		rec := e.do(http.MethodPost, "/api/scans", tc.body, withCookie(admin))
		if rec.Code != http.StatusBadRequest || errorCode(t, rec) != tc.code {
			t.Errorf("%s: %d %s, want 400 %s", tc.name, rec.Code, rec.Body, tc.code)
		}
	}
}

func TestScansCreate_RuntimeDown_503(t *testing.T) {
	e := newAuthServerWith(t, noRuntime)
	rec := e.do(http.MethodPost, "/api/scans", scanBody(hexID("a")), withCookie(e.adminToken(t)))
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != "runtime_unavailable" {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
}

func TestScansCreate_NonAdminAllowed(t *testing.T) {
	e := newScanServer(t)
	e.createUser(t, "bob")
	e.clearFlag(t, "bob")
	bob := sessionCookie(t, e.login("bob", userPass)).Value
	out := e.postScans(t, bob, hexID("b"))
	if j := out.Jobs[0]; j.TriggeredBy == nil || *j.TriggeredBy != "bob" {
		t.Fatalf("job = %+v", j)
	}
	if rec := e.do(http.MethodGet, "/api/scans", "", withCookie(bob)); rec.Code != http.StatusOK {
		t.Fatalf("GET as bob = %d", rec.Code)
	}
}

func TestScansCreate_CrossOrigin_403(t *testing.T) {
	e := newScanServer(t)
	rec := e.do(http.MethodPost, "/api/scans", scanBody(hexID("a")), withCookie(e.adminToken(t)),
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") })
	if rec.Code != http.StatusForbidden {
		t.Fatalf("code = %d", rec.Code)
	}
}

type listOut struct {
	Active []scanJobOut `json:"active"`
	Recent []scanJobOut `json:"recent"`
}

func (e *authEnv) getScans(t *testing.T, token string) listOut {
	t.Helper()
	rec := e.do(http.MethodGet, "/api/scans", "", withCookie(token))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/scans = %d %s", rec.Code, rec.Body)
	}
	return decodeInto[listOut](t, rec.Body.Bytes())
}

func TestScansList_ActiveAndRecent(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	if l := e.getScans(t, admin); l.Active == nil || l.Recent == nil || len(l.Active)+len(l.Recent) != 0 {
		t.Fatalf("empty list = %+v, want [] and []", l)
	}
	out := e.postScans(t, admin, hexID("a"), hexID("b"))
	e.finish(t, out.Jobs[0].ID, "failed", "2026-12-12T10:00:00.000Z")
	l := e.getScans(t, admin)
	if len(l.Active) != 1 || l.Active[0].ID != out.Jobs[1].ID || len(l.Recent) != 1 ||
		l.Recent[0].Status != "failed" || l.Recent[0].Error != "boom" || l.Recent[0].FinishedAt == nil {
		t.Fatalf("list = %+v", l)
	}
}

func TestScansList_DeletedUser(t *testing.T) {
	e := newScanServer(t)
	e.createUser(t, "bob")
	e.clearFlag(t, "bob")
	bob := sessionCookie(t, e.login("bob", userPass)).Value
	out := e.postScans(t, bob, hexID("b"))
	e.finish(t, out.Jobs[0].ID, "succeeded", "2026-12-12T10:00:00.000Z")
	admin := e.adminToken(t)
	if rec := e.do(http.MethodDelete, deletePath(e.userID(t, "bob")), "", withCookie(admin)); rec.Code != http.StatusNoContent {
		t.Fatalf("delete bob = %d", rec.Code)
	}
	l := e.getScans(t, admin)
	if len(l.Recent) != 1 || l.Recent[0].ID != out.Jobs[0].ID || l.Recent[0].Trigger != "user" || l.Recent[0].TriggeredBy != nil {
		t.Fatalf("recent = %+v, want bob's job with triggeredBy null", l.Recent)
	}
}

func TestScansList_ScheduleJob(t *testing.T) {
	e := newScanServer(t)
	const id, at = "01900000-0000-7000-8000-000000000030", "2026-12-12T09:00:00.000Z"
	if _, err := e.conn.Exec(`INSERT INTO schedules (id, name, frequency, time_of_day, scope, created_at, updated_at)
		VALUES (?, 'nightly', 'daily', '02:00', 'all', ?, ?)`, id, at, at); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.scans.Enqueue(context.Background(), scan.Request{
		ImageID: hexID("b"), ImageRef: "redis:7.2", Trigger: scan.TriggerSchedule,
		ScheduleID: id, ScheduleName: "nightly",
	}); err != nil {
		t.Fatal(err)
	}
	l := e.getScans(t, e.adminToken(t))
	if len(l.Active) != 1 || l.Active[0].Trigger != "schedule" || l.Active[0].TriggeredBy != nil ||
		l.Active[0].ScheduleName == nil || *l.Active[0].ScheduleName != "nightly" {
		t.Fatalf("active = %+v", l.Active)
	}
}

func TestScansLatest(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	out := e.postScans(t, admin, hexID("a"))
	e.finish(t, out.Jobs[0].ID, "succeeded", "2026-12-12T10:00:00.000Z")
	if _, err := e.conn.Exec(`INSERT INTO scan_vulnerabilities (id, scan_id, target, vulnerability_id, pkg_name,
		installed_version, severity) VALUES ('00000000-0000-7000-8000-000000000001', ?, 'os', 'CVE-1', 'openssl', '3.0', 'HIGH')`,
		out.Jobs[0].ID); err != nil {
		t.Fatal(err)
	}
	e.postScans(t, admin, hexID("b"))
	rec := e.do(http.MethodGet, "/api/scans/latest", "", withCookie(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	got := decodeInto[struct {
		Scans []scanJobOut `json:"scans"`
	}](t, rec.Body.Bytes()).Scans
	if len(got) != 2 || got[0].Status != "succeeded" || got[0].Counts == nil || got[0].Counts.High != 1 ||
		got[1].Status != "queued" || got[1].Counts != nil {
		t.Fatalf("latest = %+v", got)
	}
}

func TestScansLatest_IncludesSucceeded(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	type body struct {
		Scans     []scanJobOut  `json:"scans"`
		Succeeded *[]scanJobOut `json:"succeeded"`
	}
	get := func() body {
		t.Helper()
		rec := e.do(http.MethodGet, "/api/scans/latest", "", withCookie(admin))
		if rec.Code != http.StatusOK {
			t.Fatalf("code = %d %s", rec.Code, rec.Body)
		}
		return decodeInto[body](t, rec.Body.Bytes())
	}
	if b := get(); b.Succeeded == nil || len(*b.Succeeded) != 0 {
		t.Fatalf("succeeded = %v, want []", b.Succeeded)
	}

	ok := e.postScans(t, admin, hexID("a")).Jobs[0].ID
	e.finish(t, ok, "succeeded", "2026-12-12T10:00:00.000Z")
	rescan := e.postScans(t, admin, hexID("a")).Jobs[0].ID
	b := get()
	if len(b.Scans) != 1 || b.Scans[0].ID != rescan || b.Scans[0].Status != "queued" {
		t.Fatalf("scans = %+v", b.Scans)
	}
	s := *b.Succeeded
	if len(s) != 1 || s[0].ID != ok || s[0].Status != "succeeded" || s[0].Counts == nil {
		t.Fatalf("succeeded = %+v", s)
	}
}

func TestScansLatest_Internal500(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	id := e.postScans(t, admin, hexID("a")).Jobs[0].ID
	e.finish(t, id, "succeeded", "2026-12-12T10:00:00.000Z")
	if _, err := e.conn.Exec(`DROP TABLE scan_vulnerabilities`); err != nil {
		t.Fatal(err)
	}
	if rec := e.do(http.MethodGet, "/api/scans/latest", "", withCookie(admin)); rec.Code != http.StatusInternalServerError {
		t.Fatalf("code = %d, want 500", rec.Code)
	}
}

func TestScans_RequireSession(t *testing.T) {
	e := newScanServer(t)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/scans", scanBody(hexID("a"))},
		{http.MethodGet, "/api/scans", ""},
		{http.MethodGet, "/api/scans/latest", ""},
	} {
		if rec := e.do(c.method, c.path, c.body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s = %d, want 401", c.method, c.path, rec.Code)
		}
	}
}
