// Package ui serves the SvelteKit single-page app embedded in the binary.
package ui

import (
	"bytes"
	"compress/gzip"
	"embed"
	"fmt"
	"html"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:web/build
var webBuildFS embed.FS

// SPA serves static assets and falls back to index.html for client routes.
type SPA struct {
	staticFS   fs.FS
	fileServer http.Handler
	// gzipped holds a compressed copy of every text asset, made once at start:
	// the interface is mostly JavaScript and CSS, which shrink to a fifth.
	gzipped map[string][]byte
	built   time.Time
}

// compressible reports whether a file is text worth compressing (fonts and
// images are compressed already).
func compressible(name string) bool {
	switch path.Ext(name) {
	case ".js", ".css", ".html", ".json", ".svg", ".webmanifest", ".txt", ".map":
		return true
	}
	return false
}

func gzipAll(fsys fs.FS) map[string][]byte {
	out := map[string][]byte{}
	_ = fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !compressible(name) {
			return nil
		}
		raw, err := fs.ReadFile(fsys, name)
		if err != nil || len(raw) < 1024 {
			return nil
		}
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		_, _ = zw.Write(raw)
		_ = zw.Close()
		if buf.Len() < len(raw) {
			out[name] = buf.Bytes()
		}
		return nil
	})
	return out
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
	return &SPA{staticFS: staticFS, fileServer: http.FileServerFS(staticFS), gzipped: gzipAll(staticFS), built: time.Now()}, nil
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
		s.serve(w, r, "index.html")
		return
	}
	if strings.HasPrefix(upath, "_app/immutable/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		// index.html and version.json change with every build.
		w.Header().Set("Cache-Control", "no-cache")
	}
	s.serve(w, r, upath)
}

// ServeApp answers a request that reached an app through a route (a domain or
// a path of its owner's choice). Files of the build are served as they are;
// any other address gets the page with a note for the frontend saying which
// app lives there and under which path, so the address stays the route's.
func (s *SPA) ServeApp(w http.ResponseWriter, r *http.Request, appID, base string) {
	upath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if st, err := fs.Stat(s.staticFS, upath); upath != "" && err == nil && !st.IsDir() {
		s.ServeHTTP(w, r)
		return
	}
	page, err := fs.ReadFile(s.staticFS, "index.html")
	if err != nil {
		http.Error(w, "The web interface was not built into this binary. Run `make build`.", http.StatusServiceUnavailable)
		return
	}
	note := `<meta name="llmflow-app" content="` + html.EscapeString(appID) + `" data-base="` + html.EscapeString(base) + `">`
	out := bytes.Replace(page, []byte("<head>"), []byte("<head>"+note), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(out)
}

// serve sends a file, gzipped when the browser accepts it and a compressed
// copy exists.
func (s *SPA) serve(w http.ResponseWriter, r *http.Request, name string) {
	w.Header().Add("Vary", "Accept-Encoding")
	gz, ok := s.gzipped[name]
	if !ok || !acceptsGzip(r) || r.Header.Get("Range") != "" {
		if name == "index.html" {
			http.ServeFileFS(w, r, s.staticFS, name)
		} else {
			s.fileServer.ServeHTTP(w, r)
		}
		return
	}
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Content-Encoding", "gzip")
	http.ServeContent(w, r, "", s.built, bytes.NewReader(gz))
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		enc, q, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(enc), "gzip") && strings.ReplaceAll(q, " ", "") != "q=0" {
			return true
		}
	}
	return false
}
