package routing

import (
	"net"
	"net/url"
	"sort"
	"strings"

	"capivaraflow/internal/domain"
)

// AppURL is the address people open an app at through a domain that leads to
// it, with no slash at its end: https://shop.example.com, or
// https://example.com/shop. It is "" when no domain does, and while the
// certificate of the only one is still to come: nobody could open it yet.
//
// own is where capivaraflow itself was reached (http://192.0.2.7:7731).
// Without a public listener the domains answer at the same port, and behind
// a proxy that does the HTTPS (proxied) they come through it too.
func (r *Router) AppURL(appID string, own *url.URL, proxied bool) string {
	if r == nil || appID == "" {
		return ""
	}
	r.mu.RLock()
	var leading []domain.Route
	for _, rt := range r.routes {
		if rt.AppID == appID && !rt.Wildcard() {
			leading = append(leading, rt)
		}
	}
	r.mu.RUnlock()
	// A name that opens anywhere before one that only opens on this machine,
	// a whole domain before a path of one.
	sort.SliceStable(leading, func(i, j int) bool {
		a, b := leading[i], leading[j]
		if a.Local() != b.Local() {
			return b.Local()
		}
		if len(a.Path) != len(b.Path) {
			return len(a.Path) < len(b.Path)
		}
		return a.Host < b.Host
	})
	for _, rt := range leading {
		if at := r.address(rt, own, proxied); at != "" {
			return at
		}
	}
	return ""
}

// address is where a route answers, or "" when nobody can open it now.
func (r *Router) address(rt domain.Route, own *url.URL, proxied bool) string {
	cert := r.TLSStatus(rt).State
	r.mu.RLock()
	o := r.tls
	r.mu.RUnlock()
	scheme, port := own.Scheme, own.Port()
	switch {
	case proxied:
	case o.HTTPS && (cert == "issued" || cert == "manual"):
		scheme, port = "https", o.HTTPSPort
	case o.HTTPS && cert != "off" && cert != "disabled":
		return "" // visitors are sent to HTTPS, which has no certificate yet
	case o.HTTPPort != "":
		scheme, port = "http", o.HTTPPort
	case o.HTTPS:
		return ""
	}
	host := rt.Host
	if port != "" && (scheme != "https" || port != "443") && (scheme != "http" || port != "80") {
		host = net.JoinHostPort(host, port)
	}
	return scheme + "://" + host + strings.TrimSuffix(rt.Path, "/")
}

// AppPath is the path an app answers under at a host: that of the domain
// leading to it, or false at any other name, where it is at /apps/<id>.
func (r *Router) AppPath(host, appID string) (string, bool) {
	if r == nil || appID == "" || r.PanelHost(host) {
		return "", false
	}
	host = normHost(host)
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, wild := range []bool{false, true} {
		for _, rt := range r.routes {
			if rt.Wildcard() == wild && rt.AppID == appID && rt.HostMatches(host) {
				return rt.Path, true
			}
		}
	}
	return "", false
}
