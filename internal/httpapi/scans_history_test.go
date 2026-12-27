package httpapi

import (
	"net/http"
	"net/url"
	"testing"
)

type historyOut struct {
	Repository string       `json:"repository"`
	Scans      []scanJobOut `json:"scans"`
}

// insertJob adds one scan_jobs row straight to the database. The image does
// not have to exist on the host, as for a deleted image.
func (e *authEnv) insertJob(t *testing.T, id, imageID, ref, status string) {
	t.Helper()
	if _, err := e.conn.Exec(`INSERT INTO scan_jobs (id, image_id, image_ref, status, trigger, queued_at)
		VALUES (?, ?, ?, ?, 'schedule', '2026-12-01T10:00:00.000Z')`, id, imageID, ref, status); err != nil {
		t.Fatal(err)
	}
}

func historyPath(repo string) string { return "/api/scans/history?repo=" + url.QueryEscape(repo) }

func (e *authEnv) getHistory(t *testing.T, token, repo string, want int) historyOut {
	t.Helper()
	rec := e.do(http.MethodGet, historyPath(repo), "", withCookie(token))
	if rec.Code != want {
		t.Fatalf("GET %s = %d %s, want %d", historyPath(repo), rec.Code, rec.Body, want)
	}
	if want != http.StatusOK {
		return historyOut{}
	}
	return decodeInto[historyOut](t, rec.Body.Bytes())
}

const (
	job1 = "00000000-0000-7000-8000-000000000001"
	job2 = "00000000-0000-7000-8000-000000000002"
	job3 = "00000000-0000-7000-8000-000000000003"
	job4 = "00000000-0000-7000-8000-000000000004"
)

func TestScanHistoryOK(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	e.insertJob(t, job1, hexID("d"), "nginx:1.25.3", "queued")
	e.finish(t, job1, "succeeded", "2026-12-07T10:15:00.000Z")
	e.insertVuln(t, "00000000-0000-7000-8000-0000000000a1", job1, "os", "CVE-1", "openssl", "", "HIGH")
	e.insertJob(t, job2, hexID("d"), "nginx:1.25.3", "queued")
	e.finish(t, job2, "failed", "2026-12-08T02:00:00.000Z")
	e.insertJob(t, job3, hexID("e"), "nginx-proxy:1", "queued")
	e.insertJob(t, job4, hexID("a"), "nginx:1.27.3", "queued")

	got := e.getHistory(t, admin, "nginx", http.StatusOK)
	if got.Repository != "nginx" || len(got.Scans) != 3 {
		t.Fatalf("history = %+v", got)
	}
	for i, want := range []string{job4, job2, job1} {
		if got.Scans[i].ID != want {
			t.Fatalf("scan %d = %s, want %s", i, got.Scans[i].ID, want)
		}
	}
	if got.Scans[0].Counts != nil || got.Scans[1].Counts != nil {
		t.Errorf("counts on non-succeeded scans: %+v", got.Scans[:2])
	}
	if c := got.Scans[2].Counts; c == nil || c.High != 1 {
		t.Errorf("succeeded counts = %+v", c)
	}
}

func TestScanHistoryUnknownIsEmpty(t *testing.T) {
	e := newScanServer(t)
	got := e.getHistory(t, e.adminToken(t), "postgres", http.StatusOK)
	if got.Scans == nil || len(got.Scans) != 0 {
		t.Fatalf("scans = %#v, want []", got.Scans)
	}
}

func TestScanHistoryInvalidRepository(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	for _, path := range []string{
		"/api/scans/history",
		historyPath(""),
		historyPath("nginx:1.27"),
		historyPath("a b"),
		historyPath("nginx@sha256:abc"),
		historyPath(string(make([]byte, 256))),
	} {
		rec := e.do(http.MethodGet, path, "", withCookie(admin))
		if rec.Code != http.StatusBadRequest || decodeInto[map[string]string](t, rec.Body.Bytes())["error"] != "invalid_repository" {
			t.Errorf("GET %s = %d %s, want 400 invalid_repository", path, rec.Code, rec.Body)
		}
	}
}

func TestScanHistoryStoreError(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	if _, err := e.conn.Exec(`ALTER TABLE scan_jobs RENAME COLUMN high_count TO broken`); err != nil {
		t.Fatal(err)
	}
	e.insertJob(t, job1, hexID("a"), "nginx:1", "queued")
	e.finish(t, job1, "succeeded", "2026-12-07T10:15:00.000Z")
	e.getHistory(t, admin, "nginx", http.StatusInternalServerError)
}

func TestScanHistoryWorksWhileRuntimeDown(t *testing.T) {
	e := newAuthServerWith(t, noRuntime)
	admin := e.adminToken(t)
	e.insertJob(t, job1, hexID("f"), "nginx:1.25.2", "queued") // image gone from the host
	e.finish(t, job1, "succeeded", "2026-11-20T09:41:00.000Z")

	if got := e.getHistory(t, admin, "nginx", http.StatusOK); len(got.Scans) != 1 || got.Scans[0].ID != job1 {
		t.Fatalf("history = %+v", got)
	}
}

func TestScanHistoryRequiresSession(t *testing.T) {
	e := newScanServer(t)
	if rec := e.do(http.MethodGet, historyPath("nginx"), ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d, want 401", rec.Code)
	}
}

func TestScanHistoryRouteNotShadowedByID(t *testing.T) {
	e := newScanServer(t)
	rec := e.do(http.MethodGet, "/api/scans/history", "", withCookie(e.adminToken(t)))
	if got := decodeInto[map[string]string](t, rec.Body.Bytes())["error"]; got != "invalid_repository" {
		t.Fatalf("GET /api/scans/history without repo = %d %s, want invalid_repository (not the {id} route's not_found)", rec.Code, rec.Body)
	}
}
