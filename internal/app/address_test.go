package app

import (
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"capivaraflow/internal/config"
	"capivaraflow/internal/infra/gateway"
	"capivaraflow/internal/store"
)

// The links capivaraflow writes in messages lead to where people reach it
// now: whatever an administrator changes counts without a restart.
func TestLinksFollowTheAddressOfTheServer(t *testing.T) {
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureSystemWorkspace(t.Context()); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Address: "0.0.0.0", Port: "7731"}
	o := &ownAddress{cfg: cfg, st: st, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	says := func(when, want string) {
		t.Helper()
		o.until = time.Time{} // some seconds later
		if got := o.url(); got != want {
			t.Errorf("%s: %s, want %s", when, got, want)
		}
	}
	says("nothing known", "http://localhost:7731")
	for _, own := range []string{"http://localhost:7731", "http://127.0.0.1:7731", "http://[::1]:7731", "://", ""} {
		o.reachedAt(own)
	}
	says("an address of the machine itself", "http://localhost:7731")
	o.reachedAt("http://192.168.0.20:7731")
	o.reachedAt("http://192.168.0.20:7731")
	says("the address an administrator uses", "http://192.168.0.20:7731")
	o.reachedAt("http://10.8.0.2:7731")
	says("another one at the same time", "http://192.168.0.20:7731")
	o.used = time.Now().Add(-time.Hour)
	o.apps = func(host string) bool { return host == "shop.example.com" }
	o.reachedAt("https://shop.example.com")
	says("the domain of an application", "http://192.168.0.20:7731")
	o.reachedAt("http://10.8.0.2:7731")
	says("another one an hour later", "http://10.8.0.2:7731")
	o.used = time.Time{}
	o.reachedAt("http://192.168.0.20:7731")
	if again := (&ownAddress{cfg: cfg, st: st, log: o.log}).url(); again != "http://192.168.0.20:7731" {
		t.Errorf("after a restart: %s", again)
	}
	name := ""
	o.serveHTTPS(func() string { return name })
	says("no certificate yet", "http://192.168.0.20:7731")
	name = "https://flows.example.com:7731"
	says("the name of Domain and HTTPS", name)
	cfg.PublicHost = "capi.example.com"
	says("public_host", "https://capi.example.com")
	if err := gateway.New(st, gateway.Config{Store: st}).SeedPanel(t.Context(), "panel.example.com"); err != nil {
		t.Fatal(err)
	}
	says("the panel's domain", "https://panel.example.com")
}
