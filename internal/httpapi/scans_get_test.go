package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

type findingOut struct {
	VulnerabilityID  string   `json:"vulnerabilityId"`
	Severity         string   `json:"severity"`
	PkgName          string   `json:"pkgName"`
	InstalledVersion string   `json:"installedVersion"`
	FixedVersion     string   `json:"fixedVersion"`
	Title            string   `json:"title"`
	PrimaryURL       string   `json:"primaryUrl"`
	Targets          []string `json:"targets"`
}

type scanDetailOut struct {
	Scan struct {
		scanJobOut
		TrivyVersion string  `json:"trivyVersion"`
		DBUpdatedAt  *string `json:"dbUpdatedAt"`
	} `json:"scan"`
	Findings []findingOut `json:"findings"`
}

// insertVuln adds one vulnerability row to scanID.
func (e *authEnv) insertVuln(t *testing.T, id, scanID, target, cve, pkg, fixed, sev string) {
	t.Helper()
	if _, err := e.conn.Exec(`INSERT INTO scan_vulnerabilities (id, scan_id, target, vulnerability_id, pkg_name,
		installed_version, fixed_version, severity, title, primary_url)
		VALUES (?, ?, ?, ?, ?, '1.0', ?, ?, 'title', 'https://example.test/'||?)`,
		id, scanID, target, cve, pkg, fixed, sev, cve); err != nil {
		t.Fatal(err)
	}
	// Saving a scan stores its counts too: one per finding, whatever its targets.
	if _, err := e.conn.Exec(`UPDATE scan_jobs SET `+strings.ToLower(sev)+`_count = (SELECT count(*) FROM (
		SELECT DISTINCT vulnerability_id, pkg_name, installed_version FROM scan_vulnerabilities
		WHERE scan_id = scan_jobs.id AND severity = ?)) WHERE id = ?`, sev, scanID); err != nil {
		t.Fatal(err)
	}
}

func (e *authEnv) getScan(t *testing.T, token, id string, want int) scanDetailOut {
	t.Helper()
	rec := e.do(http.MethodGet, "/api/scans/"+id, "", withCookie(token))
	if rec.Code != want {
		t.Fatalf("GET /api/scans/%s = %d %s, want %d", id, rec.Code, rec.Body, want)
	}
	if want != http.StatusOK {
		if got := decodeInto[map[string]string](t, rec.Body.Bytes())["error"]; got == "" {
			t.Fatalf("error body = %s", rec.Body)
		}
		return scanDetailOut{}
	}
	return decodeInto[scanDetailOut](t, rec.Body.Bytes())
}

func TestGetScanSucceeded(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	id := e.postScans(t, admin, hexID("a")).Jobs[0].ID
	e.finish(t, id, "succeeded", "2026-12-12T10:00:00.000Z")
	if _, err := e.conn.Exec(`UPDATE scan_jobs SET trivy_version = '0.77.0', db_updated_at = '2026-12-11T06:00:00.000Z' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	e.insertVuln(t, "00000000-0000-7000-8000-000000000001", id, "os", "CVE-2024-10000", "openssl", "", "HIGH")
	e.insertVuln(t, "00000000-0000-7000-8000-000000000002", id, "app", "CVE-2024-10000", "openssl", "3.1", "HIGH")
	e.insertVuln(t, "00000000-0000-7000-8000-000000000003", id, "os", "CVE-2024-999", "zlib", "", "CRITICAL")

	got := e.getScan(t, admin, id, http.StatusOK)
	s := got.Scan
	if s.ID != id || s.Status != "succeeded" || s.ImageRef != "nginx:1.9" || s.TrivyVersion != "0.77.0" ||
		s.DBUpdatedAt == nil || *s.DBUpdatedAt != "2026-12-11T06:00:00Z" || s.Counts == nil ||
		s.Counts.Critical != 1 || s.Counts.High != 1 || s.FinishedAt == nil {
		t.Fatalf("scan = %+v", s)
	}
	if len(got.Findings) != 2 {
		t.Fatalf("findings = %+v", got.Findings)
	}
	f := got.Findings[0]
	if f.VulnerabilityID != "CVE-2024-999" || f.Severity != "CRITICAL" || f.FixedVersion != "" || len(f.Targets) != 1 {
		t.Fatalf("first finding = %+v", f)
	}
	f = got.Findings[1]
	if f.VulnerabilityID != "CVE-2024-10000" || f.PkgName != "openssl" || f.InstalledVersion != "1.0" ||
		f.FixedVersion != "3.1" || f.Title != "title" || f.PrimaryURL != "https://example.test/CVE-2024-10000" ||
		len(f.Targets) != 2 || f.Targets[0] != "os" || f.Targets[1] != "app" {
		t.Fatalf("second finding = %+v", f)
	}
}

func TestGetScanFailedHasEmptyFindings(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	id := e.postScans(t, admin, hexID("a")).Jobs[0].ID
	e.finish(t, id, "failed", "2026-12-12T10:00:00.000Z")
	rec := e.do(http.MethodGet, "/api/scans/"+id, "", withCookie(admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	raw := decodeInto[map[string]any](t, rec.Body.Bytes())
	if f, ok := raw["findings"].([]any); !ok || len(f) != 0 {
		t.Fatalf("findings = %#v, want []", raw["findings"])
	}
	got := decodeInto[scanDetailOut](t, rec.Body.Bytes())
	if got.Scan.Status != "failed" || got.Scan.Error != "boom" || got.Scan.Counts != nil || got.Scan.DBUpdatedAt != nil {
		t.Fatalf("scan = %+v", got.Scan)
	}
}

func TestGetScanQueued(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	id := e.postScans(t, admin, hexID("b")).Jobs[0].ID
	got := e.getScan(t, admin, id, http.StatusOK)
	if got.Scan.Status != "queued" || got.Scan.TriggeredBy == nil || *got.Scan.TriggeredBy != adminName ||
		got.Scan.TrivyVersion != "" || got.Findings == nil || len(got.Findings) != 0 {
		t.Fatalf("got = %+v", got)
	}
}

func TestGetScanMalformedID404(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	for _, id := range []string{"abc", "0193a000-0000-7000-8000-00000000000g", "sha256:" + hexID("a")[7:]} {
		e.getScan(t, admin, id, http.StatusNotFound)
	}
}

func TestGetScanUnknown404(t *testing.T) {
	e := newScanServer(t)
	e.getScan(t, e.adminToken(t), "0193a000-0000-7000-8000-000000000000", http.StatusNotFound)
}

func TestGetScanInternal500(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	id := e.postScans(t, admin, hexID("a")).Jobs[0].ID
	e.finish(t, id, "succeeded", "2026-12-12T10:00:00.000Z")
	if _, err := e.conn.Exec(`DROP TABLE scan_vulnerabilities`); err != nil {
		t.Fatal(err)
	}
	e.getScan(t, admin, id, http.StatusInternalServerError)
}

func TestGetScanRequiresSession(t *testing.T) {
	e := newScanServer(t)
	if rec := e.do(http.MethodGet, "/api/scans/0193a000-0000-7000-8000-000000000000", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d, want 401", rec.Code)
	}
}

func TestGetScanNonAdminAllowed(t *testing.T) {
	e := newScanServer(t)
	id := e.postScans(t, e.adminToken(t), hexID("a")).Jobs[0].ID
	e.createUser(t, "bob")
	e.clearFlag(t, "bob")
	bob := sessionCookie(t, e.login("bob", userPass)).Value
	e.getScan(t, bob, id, http.StatusOK)
}

func TestScansLatestStillRoutes(t *testing.T) {
	e := newScanServer(t)
	rec := e.do(http.MethodGet, "/api/scans/latest", "", withCookie(e.adminToken(t)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	if _, ok := decodeInto[map[string]any](t, rec.Body.Bytes())["scans"]; !ok {
		t.Fatalf("body = %s, want the latest body", rec.Body)
	}
}
