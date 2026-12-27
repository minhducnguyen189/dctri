package web

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

var testFS = fstest.MapFS{
	"index.html":              {Data: []byte("<app-root></app-root>")},
	"main-AB12CD34.js":        {Data: []byte("console.log(1)")},
	"chunk-DEb--Hod.js":       {Data: []byte("1")}, // names Angular really makes
	"chunk-D_FmLM8p.js":       {Data: []byte("1")},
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
	for _, p := range []string{"/main-AB12CD34.js", "/media/logo-ABCDEF12.svg", "/chunk-DEb--Hod.js", "/chunk-D_FmLM8p.js"} {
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

func TestSPA_SecurityHeaders(t *testing.T) {
	for _, p := range []string{"/", "/setup", "/main-AB12CD34.js"} {
		h := get(t, p).Header()
		csp := h.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "script-src 'self'", "object-src 'none'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: Content-Security-Policy %q lacks %q", p, csp, want)
			}
		}
		if h.Get("X-Frame-Options") != "DENY" || h.Get("Referrer-Policy") != "same-origin" {
			t.Errorf("%s: headers = %v", p, h)
		}
	}
}

func TestSPA_Gzip(t *testing.T) {
	h := Handler(testFS)
	do := func(p, accept string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("Accept-Encoding", accept)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for p, want := range map[string]struct{ body, typ string }{
		"/":                 {"<app-root></app-root>", "text/html; charset=utf-8"},
		"/main-AB12CD34.js": {"console.log(1)", "text/javascript; charset=utf-8"},
	} {
		for range 2 { // the second answer comes from memory
			rec := do(p, "br, gzip;q=0.8")
			if rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Content-Type") != want.typ {
				t.Fatalf("%s: headers = %v", p, rec.Header())
			}
			zr, err := gzip.NewReader(rec.Body)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := io.ReadAll(zr); err != nil || string(got) != want.body {
				t.Errorf("%s: body = %q, %v", p, got, err)
			}
		}
		for _, accept := range []string{"", "br", "gzip;q=0"} {
			rec := do(p, accept)
			if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != want.body {
				t.Errorf("%s with %q: %v %q", p, accept, rec.Header(), rec.Body)
			}
			if rec.Header().Get("Vary") != "Accept-Encoding" {
				t.Errorf("%s: Vary = %q", p, rec.Header().Get("Vary"))
			}
		}
	}
	if rec := do("/favicon.ico", "gzip"); rec.Header().Get("Content-Encoding") != "" {
		t.Error("favicon.ico compressed")
	}
}
