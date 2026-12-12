// Package ui serves the SvelteKit single-page app embedded in the binary.
package ui

import (
	"embed"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

//go:embed all:web/build
var webBuildFS embed.FS

// SPA serves static assets and falls back to index.html for client routes.
type SPA struct {
	staticFS   fs.FS
	fileServer http.Handler
}

// NewSPA loads the embedded build.
func init() {
	// Not in Go's table; browsers expect this type for the app manifest.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

func NewSPA() (*SPA, error) {
	staticFS, err := fs.Sub(webBuildFS, "web/build")
	if err != nil {
		return nil, fmt.Errorf("load embedded frontend: %w", err)
	}
	return &SPA{staticFS: staticFS, fileServer: http.FileServerFS(staticFS)}, nil
}

// ServeHTTP implements http.Handler.
func (s *SPA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	upath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if upath == "" {
		upath = "index.html"
	}
	if _, err := fs.Stat(s.staticFS, upath); err != nil {
		// A missing build asset (a page open from an older build asking for a
		// chunk that no longer exists) must be a 404, not index.html: the app
		// then notices and reloads itself instead of failing on bad JavaScript.
		if strings.HasPrefix(upath, "_app/") {
			http.NotFound(w, r)
			return
		}
		if _, err := fs.Stat(s.staticFS, "index.html"); err != nil {
			http.Error(w, "The web interface was not built into this binary. Run `make build`.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, s.staticFS, "index.html")
		return
	}
	if strings.HasPrefix(upath, "_app/immutable/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		// index.html and version.json change with every build.
		w.Header().Set("Cache-Control", "no-cache")
	}
	s.fileServer.ServeHTTP(w, r)
}
