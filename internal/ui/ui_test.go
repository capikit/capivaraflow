package ui

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServesGzipWhenAccepted(t *testing.T) {
	spa, err := NewSPA()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := spa.gzipped["index.html"]; !ok {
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
	s.ServeApp(w, httptest.NewRequest("GET", "/shop/prices", nil), `a"b`, "/shop")
	body := w.Body.String()
	if !strings.Contains(body, "<html") {
		t.Skip("the frontend is not built")
	}
	if !strings.Contains(body, `<meta name="capivaraflow-app" content="a&#34;b" data-base="/shop">`) {
		t.Fatalf("no note for the frontend in the page: %.300s", body)
	}
	w = httptest.NewRecorder()
	s.ServeApp(w, httptest.NewRequest("GET", "/favicon.svg", nil), "a", "/")
	if strings.Contains(w.Body.String(), "capivaraflow-app") || w.Code != 200 {
		t.Fatalf("a build file was replaced by the page: %d", w.Code)
	}
}
