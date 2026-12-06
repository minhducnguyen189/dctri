// Package web serves the compiled Angular app embedded in the binary.
//
// `make web` (and the Dockerfile) copy the Angular build output into dist/
// before `go build`. Only dist/.gitkeep is committed, so the package compiles
// without a frontend build; such a binary answers "UI not built".
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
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

// hashed matches Angular's content-hashed bundle names, e.g. main-AB12CD34.js.
var hashed = regexp.MustCompile(`-[A-Z0-9]{8,}\.(js|css|woff2?|svg|png|jpg|webp|ico)$`)

// Handler serves files from root, falling back to index.html for any path
// that is not a file, so client-side routes work on reload and deep links.
func Handler(root fs.FS) http.Handler {
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if fi, err := fs.Stat(root, name); err == nil && !fi.IsDir() {
				if hashed.MatchString(name) {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}

		index, err := fs.ReadFile(root, "index.html")
		if err != nil {
			http.Error(w, "UI not built", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	})
}
