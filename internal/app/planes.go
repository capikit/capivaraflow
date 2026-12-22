package app

import (
	"net/http"

	"capivaraflow/internal/config"
)

// Two planes. The management plane is capivaraflow's own port: the panel and
// its API, served by the server itself. The application plane is the routes,
// on the public ports. They are kept apart so that a route, a certificate or
// a domain that breaks never takes the panel away.

// routesOnOwnPort says whether routes also answer on capivaraflow's own port
// (routes.own_port): always, never, or (auto) only on a server without
// public listeners, where the own port is the only way in.
func routesOnOwnPort(cfg *config.Config) bool {
	switch cfg.RoutesOwnPort {
	case "always":
		return true
	case "never":
		return false
	}
	return cfg.HTTPAddr == "" && cfg.HTTPSAddr == ""
}

// ownPortHandler is what capivaraflow's own port serves. panel is the server
// itself; routed is the same behind the routes. A request for one of the
// machine's own addresses (an IP, localhost, its host name, public_host)
// goes straight to the panel, without asking the routes at all; the others
// go through the routes only when they answer on this port.
func ownPortHandler(panel, routed http.Handler, routesHere bool, own func(host string) bool) http.Handler {
	if !routesHere {
		return panel
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if own(r.Host) {
			panel.ServeHTTP(w, r)
			return
		}
		routed.ServeHTTP(w, r)
	})
}
