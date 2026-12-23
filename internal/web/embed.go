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

// appCSP is the app's own Content-Security-Policy.
const appCSP = "default-src 'self'; img-src 'self' data: https:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'"

// AppCSP is appCSP, with the origin of the editor in the browser (Collabora's server_name) as a
// frame the app may load when editor gives one. form-action stays open: the sign-in form's redirect
// goes on to Stalwart.
func AppCSP(editor func() string) string {
	if editor == nil {
		return appCSP
	}
	o := editor()
	if o == "" || strings.ContainsAny(o, " ;,'\"") {
		return appCSP
	}
	return appCSP + "; frame-src 'self' " + o
}

// PublicCSP is the policy of the public booking and offer pages (/book/, /t/), which load an
// organisation's or person's own style sheet: scripts and styles only from Fluyo itself and nothing
// inline, pictures and fonts from Fluyo, data: URLs and the domains the admin allowed. The preview
// (/book-preview) is the same page in an iframe of the app's Settings and Admin, with the sheet not
// yet saved inline, so it allows inline styles and its own origin as frame ancestor.
func PublicCSP(domains []string, preview bool) string {
	outside := ""
	for _, d := range domains {
		outside += " https://" + d + " https://*." + d
	}
	style, frame := "style-src 'self'", "frame-ancestors 'none'"
	if preview {
		style, frame = "style-src 'self' 'unsafe-inline'", "frame-ancestors 'self'"
	}
	return "default-src 'none'; script-src 'self'; " + style + "; img-src 'self' data:" + outside + "; font-src 'self' data:" + outside +
		"; connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'self'; object-src 'none'; " + frame
}

// isPublic reports whether path is a public page: a booking page or a time offered in a mail.
func isPublic(path string) bool {
	return strings.HasPrefix(path, "/book/") || strings.HasPrefix(path, "/t/")
}

// Handler serves the app at /. A path without a file (a route of the app) gets index.html;
// paths of the API, MCP and login get a plain 404 instead. domains are the outside domains the public
// pages may load pictures and fonts from (nil: none).
func Handler(domains func() []string, editor func() string) http.Handler {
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
			csp := AppCSP(editor)
			if isPublic(p) || p == "/book-preview" {
				var ds []string
				if domains != nil {
					ds = domains()
				}
				csp = PublicCSP(ds, p == "/book-preview")
			}
			w.Header().Set("Content-Security-Policy", csp)
			index, err := fs.ReadFile(files, "index.html")
			if err != nil {
				http.Error(w, "the web app is not built into this binary; run make web, then build again", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(index)
			return
		}
		static.ServeHTTP(w, r)
	})
}
