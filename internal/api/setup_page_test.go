package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"capivaraflow/internal/store"
)

// setupServer is a bare server with a stand-in web app, and no account.
func setupServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	spa := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "setup form") })
	s := New(Deps{Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), SPA: spa})
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv, st
}

func getNoFollow(t *testing.T, url string) (*http.Response, string) {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

// The setup page is served while no account exists; after the first one it
// redirects to sign-in without sending the form.
func TestSetupPageClosesAfterFirstAccount(t *testing.T) {
	srv, _ := setupServer(t)
	res, body := getNoFollow(t, srv.URL+"/setup")
	if res.StatusCode != http.StatusOK || body != "setup form" {
		t.Fatalf("before setup: %d %q", res.StatusCode, body)
	}
	account := `{"name":"Ana","email":"ana@example.com","password":"long enough password"}`
	if code, b := send(t, "POST", srv.URL+"/api/v1/setup", account, nil); code != http.StatusCreated {
		t.Fatalf("setup: %d %s", code, b)
	}
	for _, path := range []string{"/setup", "/setup/"} {
		res, body = getNoFollow(t, srv.URL+path)
		if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" || strings.Contains(body, "setup form") {
			t.Fatalf("%s after setup: %d %q %q", path, res.StatusCode, res.Header.Get("Location"), body)
		}
		if res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("%s may be cached: %q", path, res.Header.Get("Cache-Control"))
		}
	}
	// A replayed or crafted request (as from an intercepting proxy) is refused.
	other := `{"name":"Eve","email":"eve@example.com","password":"long enough password"}`
	if code, b := send(t, "POST", srv.URL+"/api/v1/setup", other, nil); code != http.StatusConflict {
		t.Fatalf("second setup: %d %s, want 409", code, b)
	}
}

// Many setups at once: exactly one account is created.
func TestSetupRaceCreatesOneAccount(t *testing.T) {
	srv, st := setupServer(t)
	var wg sync.WaitGroup
	codes := make(chan int, 8)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := `{"name":"U","email":"u` + string(rune('a'+i)) + `@example.com","password":"long enough password"}`
			code, _ := send(t, "POST", srv.URL+"/api/v1/setup", body, nil)
			codes <- code
		}()
	}
	wg.Wait()
	close(codes)
	created := 0
	for c := range codes {
		if c == http.StatusCreated {
			created++
		}
	}
	n, err := st.CountUsers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if created != 1 || n != 1 {
		t.Fatalf("%d setups succeeded and %d accounts exist, want 1 and 1", created, n)
	}
}
