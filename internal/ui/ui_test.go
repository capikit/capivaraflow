package ui

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func TestServesGzipWhenAccepted(t *testing.T) {
	spa, err := NewSPA()
	if err != nil {
		t.Fatal(err)
	}
	if spa.index == nil {
		t.Skip("no built interface in this checkout")
	}

	req := httptest.NewRequest(http.MethodGet, "/workflow/some-id", nil)
	req.Header.Set("Accept-Encoding", "br, gzip;q=0.8")
	rec := httptest.NewRecorder()
	spa.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", rec.Header().Get("Content-Encoding"))
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(zr)
	if !strings.Contains(strings.ToLower(string(body)), "<!doctype html>") {
		t.Fatalf("not the app page: %.80s", body)
	}

	// Without gzip in Accept-Encoding the file goes out as is.
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Encoding", "gzip;q=0")
	rec = httptest.NewRecorder()
	spa.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" || !strings.Contains(strings.ToLower(rec.Body.String()), "<!doctype html>") {
		t.Fatalf("plain response expected, got encoding %q", rec.Header().Get("Content-Encoding"))
	}
}

// An app behind a route gets the page with a note naming the app and the
// route's path; a file of the build is still served as itself.
func TestServeAppMarksThePage(t *testing.T) {
	s, err := NewSPA()
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.ServeApp(w, httptest.NewRequest("GET", "/prices", nil), `a"b`, "/shop & más")
	body := w.Body.String()
	if !strings.Contains(body, "<html") {
		t.Skip("the frontend is not built")
	}
	if !strings.Contains(body, `<meta name="capivaraflow-app" content="a&#34;b" data-base="/shop%20%26%20m%C3%A1s">`) {
		t.Fatalf("no note for the frontend in the page: %.300s", body)
	}
	// Beside others on a domain, the page asks for nothing outside its path,
	// and its own script is still the one its policy lets run.
	for _, m := range regexp.MustCompile(`(?:"|url\()(/[^"]*)`).FindAllStringSubmatch(body, -1) {
		if !strings.HasPrefix(m[1], "/shop%20%26%20m%C3%A1s") {
			t.Errorf("the page of an app on a path asks for %s", m[1])
		}
	}
	if !strings.Contains(body, `assets: "/shop%20%26%20m%C3%A1s"`) || !strings.Contains(body, `href="/shop%20%26%20m%C3%A1s/api/v1/apps/a&#34;b/manifest.webmanifest"`) {
		t.Errorf("the page of an app on a path: %.3000s", body)
	}
	if got := w.Header().Get("Content-Security-Policy"); got != pagePolicy(w.Body.Bytes()) || got == s.csp {
		t.Errorf("the policy is not the page's own: %s", got)
	}
	w = httptest.NewRecorder()
	if s.ServeApp(w, httptest.NewRequest("GET", "/", nil), "a", "/"); !strings.Contains(w.Body.String(), `"/_app/`) || !strings.Contains(w.Body.String(), `href="/api/v1/apps/a/manifest.webmanifest"`) || w.Header().Get("Content-Security-Policy") != s.csp {
		t.Errorf("an app with a domain of its own: %.300s", w.Body.String())
	}
	w = httptest.NewRecorder()
	s.ServeApp(w, httptest.NewRequest("GET", "/favicon.svg", nil), "a", "/")
	if strings.Contains(w.Body.String(), "capivaraflow-app") || w.Code != 200 {
		t.Fatalf("a build file was replaced by the page: %d", w.Code)
	}
}

// An app for everyone has its own name and description in the page, for
// search engines and link previews; any other app says nothing.
func TestServeAppSaysWhatItIs(t *testing.T) {
	s, err := newSPA(fstest.MapFS{"index.html": {Data: []byte("<html><head><title>capivaraflow</title></head></html>")}})
	if err != nil {
		t.Fatal(err)
	}
	asked := ""
	s.About = func(_ context.Context, id, path string) (string, string) {
		asked = path
		if id != "open" {
			return "", ""
		}
		return "Shop <1>", `The "best" $1`
	}
	at := func(id, base, address string) string {
		w := httptest.NewRecorder()
		s.ServeApp(w, httptest.NewRequest("GET", address, nil), id, base)
		return w.Body.String()
	}
	page := func(id string) string { return at(id, "/", "/") }
	for address, base := range map[string]string{"/prices": "/", "/prices/": "/shop"} {
		if at("open", base, address); asked != "prices" {
			t.Errorf("%s under %s is the page %q", address, base, asked)
		}
	}
	got := page("open")
	for _, want := range []string{"<title>Shop &lt;1&gt;</title>", `name="description" content="The &#34;best&#34; $1"`, `og:title`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	if got := page("members"); !strings.Contains(got, "<title>capivaraflow</title>") || strings.Contains(got, "og:") {
		t.Errorf("an app for members: %s", got)
	}
}

func packed(t *testing.T, body string) *fstest.MapFile {
	t.Helper()
	var b strings.Builder
	zw := gzip.NewWriter(&b)
	_, _ = io.WriteString(zw, body)
	zw.Close()
	return &fstest.MapFile{Data: []byte(b.String())}
}

// Files kept compressed and files kept as they are reach every client the
// same, whether or not it takes gzip or asks for a part.
func TestServesPackedFiles(t *testing.T) {
	s, err := newSPA(fstest.MapFS{
		"index.html.gz":            packed(t, "<html><head></head><script>one()</script></html>"),
		"_app/immutable/app.js.gz": packed(t, "console.log(1)"),
		"icon.svg":                 {Data: []byte("<svg/>")},
		"broken.js.gz":             {Data: []byte("not gzip")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.csp, "sha256-") {
		t.Errorf("policy: %s", s.csp)
	}
	get := func(path string, h ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		for i := 0; i < len(h); i += 2 {
			r.Header.Set(h[i], h[i+1])
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	w := get("/_app/immutable/app.js", "Accept-Encoding", "gzip")
	if w.Header().Get("Content-Encoding") != "gzip" || !strings.Contains(w.Header().Get("Content-Type"), "javascript") || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("compressed: %v", w.Header())
	}
	if w := get("/_app/immutable/app.js"); w.Body.String() != "console.log(1)" || w.Header().Get("Content-Encoding") != "" {
		t.Errorf("without gzip: %v %q", w.Header(), w.Body)
	}
	if w := get("/_app/immutable/app.js", "Accept-Encoding", "gzip", "Range", "bytes=0-6"); w.Code != http.StatusPartialContent || w.Body.String() != "console" {
		t.Errorf("a part: %d %q", w.Code, w.Body)
	}
	if w := get("/icon.svg", "Accept-Encoding", "gzip"); w.Body.String() != "<svg/>" || w.Header().Get("Content-Encoding") != "" {
		t.Errorf("a file kept as it is: %v %q", w.Header(), w.Body)
	}
	for _, page := range []string{"/", "/workflow/1", "/_app2"} {
		if w := get(page); !strings.Contains(w.Body.String(), "one()") || w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %v %q", page, w.Header(), w.Body)
		}
	}
	for path, want := range map[string]int{"/_app/immutable": 404, "/_app/old.js": 404, "/broken.js": 500} {
		if w := get(path); w.Code != want {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if _, err := newSPA(fstest.MapFS{"index.html.gz": {Data: []byte("not gzip")}}); err == nil {
		t.Error("a broken page")
	}
	if s, _ = newSPA(fstest.MapFS{}); get("/").Code != http.StatusServiceUnavailable {
		t.Error("a build without the interface")
	}
	w = httptest.NewRecorder()
	if s.ServeApp(w, httptest.NewRequest("GET", "/x", nil), "a", "/"); w.Code != http.StatusServiceUnavailable {
		t.Error("an app without the interface")
	}
}
