package app

import (
	"context"
	"fmt"
	"log/slog"

	"capivaraflow/internal/config"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// systemWorkspace makes sure capivaraflow's own workspace exists and settles the
// panel's domain. The domain lives in the "panel" route of that workspace,
// where administrators see and change it like any other route; public_host
// in the configuration only seeds it the first time. A change of the
// route's domain is served at once, and links capivaraflow writes (webhook
// addresses) follow it from the next start.
func systemWorkspace(ctx context.Context, cfg *config.Config, st *store.Store, log *slog.Logger) error {
	if err := st.EnsureSystemWorkspace(ctx); err != nil {
		return fmt.Errorf("system workspace: %w", err)
	}
	routes, err := st.Routes(ctx, domain.SystemWorkspaceID)
	if err != nil {
		return err
	}
	for _, rt := range routes {
		if rt.Panel {
			if cfg.PublicHost != "" && cfg.PublicHost != rt.Host {
				log.Warn("public_host differs from the panel route of the system workspace; the route wins",
					"public_host", cfg.PublicHost, "route", rt.Host)
			}
			cfg.PublicHost = rt.Host
			return nil
		}
	}
	if cfg.PublicHost == "" {
		return nil
	}
	_, err = st.SaveRoute(ctx, domain.Route{WorkspaceID: domain.SystemWorkspaceID, Name: "panel", Host: cfg.PublicHost, Path: "/", Panel: true})
	if err != nil {
		// Another workspace may already route this domain; the setting still works.
		log.Warn("could not create the panel route in the system workspace", "error", err)
	}
	return nil
}

// secureHost is the host whose requests count as HTTPS when secure_cookies
// was not set: public_host (or the panel route that replaced it), which
// capivaraflow serves and links to over HTTPS. An explicit secure_cookies,
// true or false, wins.
func secureHost(cfg *config.Config) string {
	if cfg.SecureCookiesSet || cfg.SecureCookies {
		return ""
	}
	return cfg.PublicHost
}
