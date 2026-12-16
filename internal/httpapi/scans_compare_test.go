package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
)

type compareRowOut struct {
	VulnerabilityID string   `json:"vulnerabilityId"`
	Severity        string   `json:"severity"`
	PkgName         string   `json:"pkgName"`
	OlderVersions   []string `json:"olderVersions"`
	NewerVersions   []string `json:"newerVersions"`
	FixedVersion    string   `json:"fixedVersion"`
	Title           string   `json:"title"`
	PrimaryURL      string   `json:"primaryUrl"`
}

type compareGroupOut struct {
	Counts struct{ Critical, High, Medium, Low, Unknown int } `json:"counts"`
	Rows   []compareRowOut                                    `json:"rows"`
}

type compareEndOut struct {
	scanJobOut
	TrivyVersion string `json:"trivyVersion"`
}

type compareOut struct {
	Older compareEndOut   `json:"older"`
	Newer compareEndOut   `json:"newer"`
	Fixed compareGroupOut `json:"fixed"`
	New   compareGroupOut `json:"new"`
	Still compareGroupOut `json:"still"`
}

func comparePath(a, b string) string { return "/api/scans/compare?a=" + a + "&b=" + b }

func (e *authEnv) getCompare(t *testing.T, token, path string, want int) (compareOut, []byte) {
	t.Helper()
	rec := e.do(http.MethodGet, path, "", withCookie(token))
	if rec.Code != want {
		t.Fatalf("GET %s = %d %s, want %d", path, rec.Code, rec.Body, want)
	}
	if want != http.StatusOK {
		return compareOut{}, rec.Body.Bytes()
	}
	return decodeInto[compareOut](t, rec.Body.Bytes()), rec.Body.Bytes()
}

// seedCompare stores two succeeded scans: job1 (older, nginx:1.25.3) and job2
// (newer, nginx:1.27.3). CVE-1/openssl is fixed, CVE-2/zlib still present and
// CVE-3/libxml2 new.
func seedCompare(t *testing.T, e *authEnv) {
	t.Helper()
	e.insertJob(t, job1, hexID("a"), "nginx:1.25.3", "queued")
	e.finish(t, job1, "succeeded", "2026-12-07T10:15:00.000Z")
	e.insertVuln(t, "00000000-0000-7000-8000-0000000000a1", job1, "os", "CVE-1", "openssl", "3.0.2", "CRITICAL")
	e.insertVuln(t, "00000000-0000-7000-8000-0000000000a2", job1, "os", "CVE-2", "zlib", "", "LOW")
	e.insertJob(t, job2, hexID("b"), "nginx:1.27.3", "queued")
	e.finish(t, job2, "succeeded", "2026-12-08T10:20:00.000Z")
	e.insertVuln(t, "00000000-0000-7000-8000-0000000000b1", job2, "os", "CVE-2", "zlib", "", "LOW")
	e.insertVuln(t, "00000000-0000-7000-8000-0000000000b2", job2, "os", "CVE-3", "libxml2", "", "MEDIUM")
}

func TestScanCompareOK(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	seedCompare(t, e)

	got, raw := e.getCompare(t, admin, comparePath(job1, job2), http.StatusOK)
	if got.Older.ID != job1 || got.Older.ImageRef != "nginx:1.25.3" || got.Newer.ID != job2 || got.Newer.ImageRef != "nginx:1.27.3" {
		t.Fatalf("ends = %+v / %+v", got.Older, got.Newer)
	}
	if got.Older.Counts == nil || got.Older.Counts.Critical != 1 || got.Older.FinishedAt == nil {
		t.Fatalf("older = %+v", got.Older)
	}
	if len(got.Fixed.Rows) != 1 || got.Fixed.Rows[0].VulnerabilityID != "CVE-1" || got.Fixed.Counts.Critical != 1 {
		t.Fatalf("fixed = %+v", got.Fixed)
	}
	f := got.Fixed.Rows[0]
	if f.PkgName != "openssl" || f.FixedVersion != "3.0.2" || f.Title != "title" || f.PrimaryURL != "https://example.test/CVE-1" ||
		len(f.OlderVersions) != 1 || f.OlderVersions[0] != "1.0" {
		t.Fatalf("fixed row = %+v", f)
	}
	if len(got.New.Rows) != 1 || got.New.Rows[0].VulnerabilityID != "CVE-3" || got.New.Counts.Medium != 1 {
		t.Fatalf("new = %+v", got.New)
	}
	if len(got.Still.Rows) != 1 || got.Still.Rows[0].VulnerabilityID != "CVE-2" || got.Still.Counts.Low != 1 {
		t.Fatalf("still = %+v", got.Still)
	}

	// Empty version lists are [], not null.
	var probe struct {
		Fixed struct {
			Rows []map[string]json.RawMessage `json:"rows"`
		} `json:"fixed"`
		New struct {
			Rows []map[string]json.RawMessage `json:"rows"`
		} `json:"new"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		t.Fatal(err)
	}
	if s := string(probe.Fixed.Rows[0]["newerVersions"]); s != "[]" {
		t.Errorf("fixed newerVersions = %s, want []", s)
	}
	if s := string(probe.New.Rows[0]["olderVersions"]); s != "[]" {
		t.Errorf("new olderVersions = %s, want []", s)
	}
}

func TestScanCompareSameBodyEitherOrder(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	seedCompare(t, e)
	_, ab := e.getCompare(t, admin, comparePath(job1, job2), http.StatusOK)
	_, ba := e.getCompare(t, admin, comparePath(job2, job1), http.StatusOK)
	if string(ab) != string(ba) {
		t.Fatalf("bodies differ:\n%s\n%s", ab, ba)
	}
}

func TestScanCompareInvalidIDs(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	for _, path := range []string{
		"/api/scans/compare",
		"/api/scans/compare?a=" + job1,
		comparePath(job1, "nope"),
		comparePath("nope", job1),
		comparePath(job1, job1),
	} {
		_, body := e.getCompare(t, admin, path, http.StatusBadRequest)
		if got := decodeInto[map[string]string](t, body)["error"]; got != "invalid_ids" {
			t.Errorf("GET %s error = %q, want invalid_ids", path, got)
		}
	}
}

func TestScanCompareNotFound(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	seedCompare(t, e)
	_, body := e.getCompare(t, admin, comparePath(job1, job4), http.StatusNotFound)
	if got := decodeInto[map[string]string](t, body)["error"]; got != "not_found" {
		t.Fatalf("error = %q, want not_found", got)
	}
}

func TestScanCompareNotSucceeded(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	seedCompare(t, e)
	e.insertJob(t, job3, hexID("c"), "nginx:1.28", "queued")
	_, body := e.getCompare(t, admin, comparePath(job1, job3), http.StatusConflict)
	if got := decodeInto[map[string]string](t, body)["error"]; got != "not_succeeded" {
		t.Fatalf("error = %q, want not_succeeded", got)
	}
	e.finish(t, job3, "failed", "2026-12-09T10:00:00.000Z")
	e.getCompare(t, admin, comparePath(job3, job2), http.StatusConflict)
}

func TestScanCompareStoreError(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	seedCompare(t, e)
	if _, err := e.conn.Exec(`DROP TABLE scan_vulnerabilities`); err != nil {
		t.Fatal(err)
	}
	e.getCompare(t, admin, comparePath(job1, job2), http.StatusInternalServerError)
}

func TestScanCompareWorksWhileRuntimeDown(t *testing.T) {
	e := newAuthServerWith(t, noRuntime)
	admin := e.adminToken(t)
	seedCompare(t, e)
	if got, _ := e.getCompare(t, admin, comparePath(job2, job1), http.StatusOK); got.Older.ID != job1 {
		t.Fatalf("older = %+v", got.Older)
	}
}

func TestScanCompareRequiresSession(t *testing.T) {
	e := newScanServer(t)
	if rec := e.do(http.MethodGet, comparePath(job1, job2), ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d, want 401", rec.Code)
	}
}

func TestScanCompareRouteNotShadowedByID(t *testing.T) {
	e := newScanServer(t)
	rec := e.do(http.MethodGet, "/api/scans/compare", "", withCookie(e.adminToken(t)))
	if got := decodeInto[map[string]string](t, rec.Body.Bytes())["error"]; got != "invalid_ids" {
		t.Fatalf("GET /api/scans/compare = %d %s, want invalid_ids (not the {id} route's not_found)", rec.Code, rec.Body)
	}
}
