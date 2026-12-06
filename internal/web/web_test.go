package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

var testFS = fstest.MapFS{
	"index.html":              {Data: []byte("<app-root></app-root>")},
	"main-AB12CD34.js":        {Data: []byte("console.log(1)")},
	"favicon.ico":             {Data: []byte("ico")},
	"media/logo-ABCDEF12.svg": {Data: []byte("<svg/>")},
}

func get(t *testing.T, p string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	Handler(testFS).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
	return rec
}

func TestSPA_ServesExistingAsset(t *testing.T) {
	rec := get(t, "/favicon.ico")
	if rec.Code != http.StatusOK || rec.Body.String() != "ico" {
		t.Fatalf("code=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "" {
		t.Errorf("unhashed asset got Cache-Control %q", rec.Header().Get("Cache-Control"))
	}
}

func TestSPA_UnknownPathServesIndex(t *testing.T) {
	for _, p := range []string{"/", "/setup", "/images/abc", "/index.html", "/media"} {
		rec := get(t, p)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<app-root>") {
			t.Errorf("%s: code=%d body=%q", p, rec.Code, rec.Body.String())
		}
	}
}

func TestSPA_HashedAssetIsImmutable(t *testing.T) {
	for _, p := range []string{"/main-AB12CD34.js", "/media/logo-ABCDEF12.svg"} {
		rec := get(t, p)
		if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
			t.Errorf("%s: Cache-Control = %q", p, got)
		}
	}
}

func TestSPA_IndexIsNoCache(t *testing.T) {
	rec := get(t, "/")
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
}

func TestSPA_MissingIndexSays500(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(fstest.MapFS{".gitkeep": {}}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "UI not built") {
		t.Fatalf("code=%d body=%q", rec.Code, rec.Body.String())
	}
}
