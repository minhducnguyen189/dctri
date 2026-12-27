// Package web serves the compiled Angular app embedded in the binary.
//
// `make web` (and the Dockerfile) copy the Angular build output into dist/
// before `go build`. Only dist/.gitkeep is committed, so the package compiles
// without a frontend build; such a binary answers "UI not built".
package web

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

//go:embed all:dist
var embedded embed.FS

// Dist is the embedded Angular build.
var Dist fs.FS = mustSub(embedded, "dist")

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

// hashed matches Angular's content-hashed bundle names: 8 URL-safe base64
// characters, e.g. main-AB12CD34.js or chunk-DEb--Hod.js.
var hashed = regexp.MustCompile(`-[A-Za-z0-9_-]{8}\.(js|css|woff2?|svg|png|jpg|webp|ico)$`)

// contentSecurityPolicy allows only the app's own files. Angular adds component
// styles as <style> elements, hence 'unsafe-inline' for styles. The build must
// not inline critical CSS (angular.json): that needs an inline script handler.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; font-src 'self' data:; object-src 'none'; base-uri 'self'; " +
	"form-action 'self'; frame-ancestors 'none'"

// compressible are the text formats worth sending compressed.
var compressible = map[string]bool{".js": true, ".css": true, ".html": true, ".svg": true, ".json": true, ".txt": true}

// Handler serves files from root, falling back to index.html for any path
// that is not a file, so client-side routes work on reload and deep links.
func Handler(root fs.FS) http.Handler {
	files := http.FileServerFS(root)
	zipped := &gzipCache{root: root}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if fi, err := fs.Stat(root, name); err == nil && !fi.IsDir() {
				if hashed.MatchString(name) {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				if !zipped.serve(w, r, name) {
					files.ServeHTTP(w, r)
				}
				return
			}
		}

		index, err := fs.ReadFile(root, "index.html")
		if err != nil {
			http.Error(w, "UI not built", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		if zipped.serve(w, r, "index.html") {
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})
}

// gzipCache compresses each file once, when it is first asked for. The files
// are embedded, so they never change.
type gzipCache struct {
	root  fs.FS
	files sync.Map // name → func() []byte
}

// serve answers with the compressed file, or reports false when the client or
// the file type doesn't call for it.
func (c *gzipCache) serve(w http.ResponseWriter, r *http.Request, name string) bool {
	if !compressible[path.Ext(name)] {
		return false
	}
	w.Header().Set("Vary", "Accept-Encoding")
	if !acceptsGzip(r.Header.Get("Accept-Encoding")) {
		return false
	}
	once, _ := c.files.LoadOrStore(name, sync.OnceValue(func() []byte { return compress(c.root, name) }))
	data := once.(func() []byte)()
	if data == nil {
		return false
	}
	w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
	return true
}

func compress(root fs.FS, name string) []byte {
	data, err := fs.ReadFile(root, name)
	if err != nil {
		return nil
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression) // the level is valid
	_, _ = zw.Write(data)                                    // a Buffer never fails
	_ = zw.Close()
	return buf.Bytes()
}

func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		coding, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			continue
		}
		q, ok := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q=")
		if !ok {
			return true
		}
		weight, err := strconv.ParseFloat(q, 64)
		return err == nil && weight > 0
	}
	return false
}
