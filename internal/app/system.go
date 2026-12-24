package app

import (
	"context"
	"fmt"
	"log/slog"

	"capivaraflow/internal/config"
	"capivaraflow/internal/infra/gateway"
	"capivaraflow/internal/store"
)

// systemWorkspace makes sure capivaraflow's own workspace exists and settles the
// panel's domain: the one that leads to the panel in that workspace, where
// administrators see and change it like any other; public_host in the
// configuration only seeds it the first time. A change is served at once,
// and links capivaraflow writes (webhook addresses) follow it from the next
// start.
func systemWorkspace(ctx context.Context, cfg *config.Config, st *store.Store, log *slog.Logger) error {
	if err := st.EnsureSystemWorkspace(ctx); err != nil {
		return fmt.Errorf("system workspace: %w", err)
	}
	domains := gateway.New(st, gateway.Config{Store: st})
	host, err := domains.PanelDomain(ctx)
	if err != nil {
		return err
	}
	if host != "" {
		if cfg.PublicHost != "" && cfg.PublicHost != host {
			log.Warn("public_host differs from the domain that leads to the panel in the system workspace; the domain wins",
				"public_host", cfg.PublicHost, "domain", host)
		}
		cfg.PublicHost = host
		return nil
	}
	if cfg.PublicHost == "" {
		return nil
	}
	if err := domains.SeedPanel(ctx, cfg.PublicHost); err != nil {
		// Another workspace may already have this domain; the setting still works.
		log.Warn("could not create the panel's domain in the system workspace", "error", err)
	}
	return nil
}

// secureHost is the host whose requests count as HTTPS when secure_cookies
// was not set: public_host (or the panel's domain that replaced it), which
// capivaraflow serves and links to over HTTPS. An explicit secure_cookies,
// true or false, wins.
func secureHost(cfg *config.Config) string {
	if cfg.SecureCookiesSet || cfg.SecureCookies {
		return ""
	}
	return cfg.PublicHost
}
