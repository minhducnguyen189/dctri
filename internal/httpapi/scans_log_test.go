package httpapi

import (
	"net/http"
	"testing"
)

func TestScanLog(t *testing.T) {
	e := newScanServer(t)
	admin := e.adminToken(t)
	id := e.postScans(t, admin, hexID("a")).Jobs[0].ID
	get := func(id string, want int) map[string]string {
		t.Helper()
		rec := e.do(http.MethodGet, "/api/scans/"+id+"/log", "", withCookie(admin))
		if rec.Code != want {
			t.Fatalf("GET log of %s = %d %s, want %d", id, rec.Code, rec.Body, want)
		}
		return decodeInto[map[string]string](t, rec.Body.Bytes())
	}
	if got, ok := get(id, http.StatusOK)["log"]; !ok || got != "" {
		t.Fatalf("queued log = %q, %v", got, ok)
	}
	if _, err := e.conn.Exec(`UPDATE scan_jobs SET log = 'hello' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if got := get(id, http.StatusOK)["log"]; got != "hello" {
		t.Fatalf("log = %q", got)
	}
	for _, bad := range []string{"abc", "0190a000-0000-7000-8000-0000000000ff"} {
		if got := get(bad, http.StatusNotFound)["error"]; got != "not_found" {
			t.Fatalf("error = %q", got)
		}
	}
	if rec := e.do(http.MethodGet, "/api/scans/"+id+"/log", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed out = %d, want 401", rec.Code)
	}
}
