// Package ui serves the SvelteKit single-page app embedded in the binary.
package ui

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

//go:embed all:web/build
var webBuildFS embed.FS

// SPA serves static assets and falls back to index.html for client routes.
type SPA struct {
	// The build, whose text files are kept compressed (scripts/pack):
	// app.js is there as app.js.gz, and is sent as it is to browsers, which
	// all take gzip.
	staticFS fs.FS
	built    time.Time
	// index is the page every address of the interface gets.
	index []byte
	// About names a page of an app (by its path, "" is the home page) and says
	// what it is about; empty when the app is not for everyone.
	About func(ctx context.Context, appID, path string) (name, description string)
	// csp is the Content-Security-Policy of the interface's page.
	csp string
}

var inlineScriptRE = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// pagePolicy builds the Content-Security-Policy of the interface: scripts
// only from this server, plus the one inline script of the build (by its
// hash). A javascript: link or injected markup then cannot run anything,
// whatever slipped past the checks on what members save.
func pagePolicy(index []byte) string {
	scripts := "script-src 'self'"
	for _, m := range inlineScriptRE.FindAllSubmatch(index, -1) {
		sum := sha256.Sum256(m[1])
		scripts += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return strings.Join([]string{
		"default-src 'self'", scripts, "style-src 'self' 'unsafe-inline'",
		"img-src 'self' data: blob: https: http:", "media-src 'self' blob: https: http:", "font-src 'self' data:",
		"connect-src 'self'", "worker-src 'self' blob:", "frame-src 'self' https:", "object-src 'none'",
		"base-uri 'self'", "form-action 'self'", "frame-ancestors 'none'",
	}, "; ")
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
	return newSPA(staticFS)
}

func newSPA(files fs.FS) (*SPA, error) {
	s := &SPA{staticFS: files, built: time.Now()}
	if f, packed := s.open("index.html"); f != nil {
		defer f.Close()
		var err error
		if s.index, err = content(f, packed); err != nil {
			return nil, fmt.Errorf("read the embedded page: %w", err)
		}
		s.csp = pagePolicy(s.index)
	}
	return s, nil
}

// open finds a file of the build and tells whether it is kept compressed;
// nil when there is none.
func (s *SPA) open(name string) (f fs.File, packed bool) {
	for _, n := range []string{name + ".gz", name} {
		f, err := s.staticFS.Open(n)
		if err != nil {
			continue
		}
		if st, err := f.Stat(); err == nil && !st.IsDir() {
			return f, n != name
		}
		f.Close()
	}
	return nil, false
}

// content is a file as it was before it was compressed.
func content(f io.Reader, packed bool) ([]byte, error) {
	if packed {
		zr, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		f = zr
	}
	return io.ReadAll(f)
}

// ServeHTTP implements http.Handler.
func (s *SPA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	upath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if upath == "" {
		upath = "index.html"
	}
	f, packed := s.open(upath)
	if f == nil {
		// A missing build asset (a page open from an older build asking for a
		// chunk that no longer exists) must be a 404, not index.html: the app
		// then notices and reloads itself instead of failing on bad JavaScript.
		if strings.HasPrefix(upath, "_app/") {
			http.NotFound(w, r)
			return
		}
		if f, packed = s.open("index.html"); f == nil {
			http.Error(w, "The web interface was not built into this binary. Run `make build`.", http.StatusServiceUnavailable)
			return
		}
		upath = "index.html"
	}
	defer f.Close()
	if upath == "index.html" {
		s.policy(w)
	}
	if strings.HasPrefix(upath, "_app/immutable/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		// index.html and version.json change with every build.
		w.Header().Set("Cache-Control", "no-cache")
	}
	s.serve(w, r, upath, f, packed)
}

// ServeApp answers a request that reached an app through a route (a domain or
// a path of its owner's choice): r asks for an address of the app, without the
// path it is under (base). Files of the build are served as they are; any
// other address gets the page with a note for the frontend saying which app
// lives there and under which path, so the address stays the route's.
func (s *SPA) ServeApp(w http.ResponseWriter, r *http.Request, appID, base string) {
	upath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if f, _ := s.open(upath); upath != "" && f != nil {
		f.Close()
		s.ServeHTTP(w, r)
		return
	}
	if s.index == nil {
		http.Error(w, "The web interface was not built into this binary. Run `make build`.", http.StatusServiceUnavailable)
		return
	}
	// As it is in an address (/card%C3%A1pio), which is safe in an attribute too.
	at := strings.ReplaceAll((&url.URL{Path: base}).EscapedPath(), "&", "%26")
	note := `<meta name="capivaraflow-app" content="` + html.EscapeString(appID) + `" data-base="` + at + `">`
	out := bytes.Replace(under(s.index, at), []byte("<head>"), []byte("<head>"+note), 1)
	// On the home screen of a phone it is this app, not the panel. With
	// credentials: the server only names an app to who may open it.
	out = manifestRE.ReplaceAllLiteral(out, []byte(`<link rel="manifest" crossorigin="use-credentials" href="`+
		strings.TrimSuffix(at, "/")+`/api/v1/apps/`+html.EscapeString(appID)+`/manifest.webmanifest">`))
	if s.About != nil {
		if name, description := s.About(r.Context(), appID, upath); name != "" {
			out = titleRE.ReplaceAllLiteral(out, []byte(aboutApp(name, description)))
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if s.csp != "" {
		w.Header().Set("Content-Security-Policy", pagePolicy(out))
	}
	_, _ = w.Write(out)
}

var manifestRE = regexp.MustCompile(`<link rel="manifest"[^>]*>`)

// under is the page as it is for an app under a path of a domain that others
// share: it takes the interface's files from under that path too.
func under(page []byte, at string) []byte {
	if at == "/" {
		return page
	}
	return []byte(strings.NewReplacer(
		`"/_app/`, `"`+at+`/_app/`,
		`"/apple-touch-icon.png"`, `"`+at+`/apple-touch-icon.png"`,
		// The one address the scripts make by themselves (version.json).
		`base: "",`, `base: "", assets: "`+at+`",`,
	).Replace(string(page)))
}

var titleRE = regexp.MustCompile(`<title>[^<]*</title>`)

// aboutApp is what search engines and link previews, which do not run the
// page, show of an app.
func aboutApp(name, description string) string {
	name, description = html.EscapeString(name), html.EscapeString(description)
	head := `<title>` + name + `</title><meta property="og:title" content="` + name + `">`
	if description != "" {
		head += `<meta name="description" content="` + description + `"><meta property="og:description" content="` + description + `">`
	}
	return head
}

func (s *SPA) policy(w http.ResponseWriter) {
	if s.csp != "" {
		w.Header().Set("Content-Security-Policy", s.csp)
	}
}

// serve sends a file of the build: a compressed one as it is when the browser
// accepts gzip, opened for the few clients that do not.
func (s *SPA) serve(w http.ResponseWriter, r *http.Request, name string, f fs.File, packed bool) {
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if packed {
		w.Header().Add("Vary", "Accept-Encoding")
	}
	body, seeks := f.(io.ReadSeeker) // embedded files do
	if packed && seeks && acceptsGzip(r) && r.Header.Get("Range") == "" {
		w.Header().Set("Content-Encoding", "gzip")
	} else if packed || !seeks {
		raw, err := content(f, packed)
		if err != nil {
			http.Error(w, "could not read the file", http.StatusInternalServerError)
			return
		}
		body = bytes.NewReader(raw)
	}
	http.ServeContent(w, r, name, s.built, body)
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
