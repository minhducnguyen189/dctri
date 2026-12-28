package httpapi

import (
	"net/http"
	"testing"
)

func (e *authEnv) deleteScan(t *testing.T, token, id string, want int, wantErr string) {
	t.Helper()
	rec := e.do(http.MethodDelete, "/api/scans/"+id, "", withCookie(token))
	if rec.Code != want {
		t.Fatalf("DELETE /api/scans/%s = %d %s, want %d", id, rec.Code, rec.Body, want)
	}
	if wantErr != "" {
		if got := decodeInto[map[string]string](t, rec.Body.Bytes())["error"]; got != wantErr {
			t.Fatalf("error = %q, want %q", got, wantErr)
		}
	}
}

func TestDeleteScan(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	queued := e.postScans(t, admin, hexID("a")).Jobs[0].ID
	done := e.postScans(t, admin, hexID("b")).Jobs[0].ID
	e.finish(t, done, "succeeded", "2026-12-12T10:00:00.000Z")

	for _, id := range []string{queued, done} {
		e.deleteScan(t, admin, id, http.StatusNoContent, "")
		e.getScan(t, admin, id, http.StatusNotFound)
		e.deleteScan(t, admin, id, http.StatusNotFound, "not_found")
	}
	if l := e.getScans(t, admin); len(l.Active) != 0 || len(l.Recent) != 0 {
		t.Fatalf("list = %+v, want empty", l)
	}
}

func TestDeleteScanRunning409(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	id := e.postScans(t, admin, hexID("a")).Jobs[0].ID
	if _, err := e.conn.Exec(`UPDATE scan_jobs SET status = 'running', started_at = queued_at WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	e.deleteScan(t, admin, id, http.StatusConflict, "scan_running")
	e.getScan(t, admin, id, http.StatusOK)
}

func TestDeleteScanMalformedID404(t *testing.T) {
	e := newScanServer(t)
	e.deleteScan(t, e.adminToken(t), "abc", http.StatusNotFound, "not_found")
}

func TestDeleteScanNeedsSession(t *testing.T) {
	e := newScanServer(t)
	id := e.postScans(t, e.adminToken(t), hexID("a")).Jobs[0].ID
	if rec := e.do(http.MethodDelete, "/api/scans/"+id, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d, want 401", rec.Code)
	}
}
