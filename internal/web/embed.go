// Package web serves the built web app from the fluyo binary. `make web` builds web/ into dist here.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

// dist holds .gitkeep alone until `make web` has run, so the Go build works without Node.
//
//go:embed all:dist
var dist embed.FS

// Handler serves the app at /. A path without a file (a route of the app) gets index.html;
// paths of the API, MCP and login get a plain 404 instead.
func Handler() http.Handler {
	files, _ := fs.Sub(dist, "dist")
	static := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		for _, own := range []string{"/api/", "/auth/", "/mcp", "/healthz"} {
			if strings.HasPrefix(p, own) {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(p, "/assets/") {
			// Vite puts a content hash in every asset name.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			static.ServeHTTP(w, r)
			return
		}
		if _, err := fs.Stat(files, strings.TrimPrefix(p, "/")); err != nil || p == "/" || strings.HasSuffix(p, "/") {
			index, err := fs.ReadFile(files, "index.html")
			if err != nil {
				http.Error(w, "the web app is not built into this binary; run make web, then build again", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: https:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
			_, _ = w.Write(index)
			return
		}
		static.ServeHTTP(w, r)
	})
}
