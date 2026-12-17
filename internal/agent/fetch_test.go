package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"capivaraflow/internal/netguard"
)

// A page the assistant reads may tell it to fetch this server's own API or
// the cloud's metadata: the fetch goes through the outbound guard, redirects
// included.
func TestFetchURLIsGuarded(t *testing.T) {
	restore := netguard.Swap(netguard.Config{})
	defer restore()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("secret")) }))
	defer srv.Close()
	r := &run{ctx: context.Background()}
	for _, u := range []string{srv.URL + "/api/v1/health", "http://localhost:7731/", "http://169.254.169.254/latest/meta-data/", "http://[::1]:7731/"} {
		if out, err := r.fetchURL(map[string]any{"url": u}); !netguard.IsBlocked(err) {
			t.Errorf("%s: %v %v", u, out, err)
		}
	}
}
