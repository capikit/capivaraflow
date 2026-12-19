package domain

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Route sends web requests for a host and path to an application (a
// service's container port) or to a public app, served by capivaraflow's own
// HTTP server. A Kubernetes Ingress rule, simplified.
type Route struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId"`
	Name        string `json:"name"`
	// Host is the domain the request asks for (shop.example.com); empty
	// matches any host, and then Path must not overlap capivaraflow's own pages.
	Host string `json:"host,omitempty"`
	// Path is a prefix: /shop matches /shop and /shop/cart. Default "/".
	Path string `json:"path"`
	// Exactly one target: a service and one of its container ports, several
	// services sharing the traffic by weight (Split), or an app.
	Service string         `json:"service,omitempty"`
	Port    int            `json:"port,omitempty"`
	Split   []RouteBackend `json:"split,omitempty"`
	App     string         `json:"app,omitempty"` // the app's name in its workspace (slug)
	// AppID is the app's id, which is its address (/apps/<id>); read from
	// the app each time, never stored with the route.
	AppID string `json:"appId,omitempty"`
	// Panel makes the route answer with capivaraflow's own panel: the domain the
	// instance is reached at. Only in the system workspace.
	Panel bool `json:"panel,omitempty"`
	// StripPath removes Path before passing the request to the service.
	StripPath bool `json:"stripPath,omitempty"`
	// TLS says how the route is served on the public listeners (http_addr,
	// https_addr): auto (a certificate from the ACME CA, the default for a
	// route with a host), manual (capivaraflow's own certificate, tls.cert_file) or
	// off (plain HTTP, no redirect).
	TLS string `json:"tls,omitempty"`
	// Protocol is http (the default: a domain and a path) or tcp: a port of
	// the server (ListenPort) passed whole to the service's port, for
	// databases and other programs that do not speak HTTP.
	Protocol   string    `json:"protocol,omitempty"`
	ListenPort int       `json:"listenPort,omitempty"`
	CreatedBy  string    `json:"createdBy,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// RouteBackend is one service of a route that splits its traffic: it gets
// Weight parts of every hundred requests (weights need not add up to 100).
type RouteBackend struct {
	Service string `json:"service"`
	Port    int    `json:"port,omitempty"`
	Weight  int    `json:"weight"`
}

// Backends are the services a route sends requests to: its split, or its
// one service with all the weight.
func (r Route) Backends() []RouteBackend {
	if len(r.Split) > 0 {
		return r.Split
	}
	if r.Service == "" {
		return nil
	}
	return []RouteBackend{{Service: r.Service, Port: r.Port, Weight: 1}}
}

// Wildcard reports whether the route answers every name one level under a
// domain (*.example.com answers shop.example.com, not example.com).
func (r Route) Wildcard() bool { return strings.HasPrefix(r.Host, "*.") }

// Local reports whether the route's name is under .localhost, which browsers
// send to the computer they run on: no certificate is ever issued for it.
func (r Route) Local() bool { return r.Host == "localhost" || strings.HasSuffix(r.Host, ".localhost") }

// HostMatches reports whether a request for host reaches the route: the
// same name, or one name under a wildcard's domain.
func (r Route) HostMatches(host string) bool {
	if r.Host == host {
		return true
	}
	if !r.Wildcard() {
		return false
	}
	label, rest, ok := strings.Cut(host, ".")
	return ok && label != "" && rest == r.Host[2:]
}

// Route TLS modes.
const (
	TLSAuto   = "auto"
	TLSManual = "manual"
	TLSOff    = "off"
)

// TLSMode is the route's effective TLS mode: auto unless said otherwise.
func (r Route) TLSMode() string {
	if r.TLS == "" {
		return TLSAuto
	}
	return r.TLS
}

// CertStatus is the state of a route's HTTPS certificate, computed by the
// server (never stored with the route).
type CertStatus struct {
	// State: off (plain HTTP), manual (capivaraflow's own certificate), disabled
	// (auto, but automatic HTTPS is not configured), pending (not issued yet),
	// issued or error.
	State     string     `json:"state"`
	Issuer    string     `json:"issuer,omitempty"`
	NotBefore *time.Time `json:"notBefore,omitempty"`
	NotAfter  *time.Time `json:"notAfter,omitempty"`
	Error     string     `json:"error,omitempty"`
	// NextTry is when a failed request is tried again.
	NextTry *time.Time `json:"nextTry,omitempty"`
}

// RouteView is a route with its certificate status, as the API lists it.
type RouteView struct {
	Route
	TLSStatus *CertStatus `json:"tlsStatus,omitempty"`
	// Workspace is the workspace's name, in lists across workspaces.
	Workspace string `json:"workspace,omitempty"`
}

var hostRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Normalize fills defaults and validates.
func (r *Route) Normalize() error {
	r.Name = strings.ToLower(strings.TrimSpace(r.Name))
	if !serviceNameRe.MatchString(r.Name) {
		return Invalid("name", "use lowercase letters, digits and dashes (like shop or api-v2)")
	}
	r.Protocol = strings.ToLower(strings.TrimSpace(r.Protocol))
	switch r.Protocol {
	case "", ProtocolHTTP:
		r.Protocol = ""
		if r.ListenPort != 0 {
			return Invalid("listenPort", "a port of the server is for tcp routes (protocol: tcp); an http route answers a domain")
		}
	case ProtocolTCP:
		return r.normalizeTCP()
	default:
		return Invalid("protocol", "use http (a domain and a path, the default) or tcp (a port of the server)")
	}
	r.Host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(r.Host)), ".")
	// Every route has a domain of its own. A path on capivaraflow's own address
	// would share the panel's origin: the application's pages could act as
	// the signed-in person who opens them.
	if r.Host == "" {
		return Invalid("host", "a route needs a domain, like shop.example.com")
	}
	name := strings.TrimPrefix(r.Host, "*.")
	if !hostRe.MatchString(name) || strings.Contains(name, "*") {
		return Invalid("host", "use a domain name like shop.example.com or *.example.com, without http:// or a port")
	}
	if r.Wildcard() && !strings.Contains(name, ".") {
		return Invalid("host", "a wildcard covers names under a domain of yours, like *.example.com; name each local address (shop.localhost)")
	}
	r.Path = strings.TrimSpace(r.Path)
	if r.Path == "" {
		r.Path = "/"
	}
	if !strings.HasPrefix(r.Path, "/") || strings.ContainsAny(r.Path, "?#* ") {
		return Invalid("path", "the path starts with / and has no spaces, ? or #")
	}
	if len(r.Path) > 1 {
		r.Path = strings.TrimSuffix(r.Path, "/")
	}
	r.TLS = strings.ToLower(strings.TrimSpace(r.TLS))
	switch {
	case r.TLS == "" && r.Local():
		// No certificate authority signs .localhost: plain HTTP.
		r.TLS = TLSOff
	case r.TLS == "":
		r.TLS = TLSAuto
	case r.TLS != TLSAuto && r.TLS != TLSManual && r.TLS != TLSOff:
		return Invalid("tls", "use auto (a certificate is requested for the domain), manual (capivaraflow's own certificate) or off")
	}
	r.Service = strings.TrimSpace(r.Service)
	r.App = strings.TrimSpace(r.App)
	if err := r.normalizeSplit(); err != nil {
		return err
	}
	switch {
	case r.Panel:
		if r.Path != "/" {
			return Invalid("path", "the panel's route takes all of its domain (path /)")
		}
		if r.Service != "" || r.App != "" || len(r.Split) > 0 {
			return Invalid("panel", "a route goes to the panel, to an application or to an app: choose one")
		}
		r.Port, r.StripPath = 0, false
	case len(r.Split) > 0 && (r.Service != "" || r.App != ""):
		return Invalid("split", "a route either splits its traffic between services or goes to one service or app")
	case len(r.Split) > 0:
		r.Port, r.App = 0, ""
	case r.Service != "" && r.App != "":
		return Invalid("service", "a route goes to an application or to an app, not both")
	case r.Service == "" && r.App == "":
		return Invalid("service", "choose the application or the app this route goes to")
	case r.Service != "" && (r.Port < 1 || r.Port > 65535):
		return Invalid("port", "the port the application listens on inside its containers, from 1 to 65535")
	case r.App != "":
		r.Port, r.StripPath = 0, false
	}
	return nil
}

// normalizeSplit checks the services that share a route's traffic.
func (r *Route) normalizeSplit() error {
	if len(r.Split) == 0 {
		r.Split = nil
		return nil
	}
	if len(r.Split) == 1 {
		return Invalid("split", "a split needs two services or more; send a route to one service with service and port")
	}
	if len(r.Split) > 10 {
		return Invalid("split", "a route splits its traffic between 10 services at most")
	}
	seen, total := map[string]bool{}, 0
	for i := range r.Split {
		b := &r.Split[i]
		b.Service = strings.TrimSpace(b.Service)
		if b.Service == "" {
			return Invalid("split", "each part of a split names its service")
		}
		key := fmt.Sprintf("%s:%d", b.Service, b.Port)
		if seen[key] {
			return Invalid("split", "the split names "+b.Service+" twice")
		}
		seen[key] = true
		if b.Port < 0 || b.Port > 65535 {
			return Invalid("split", "a port goes from 1 to 65535")
		}
		if b.Weight < 0 || b.Weight > 1000 {
			return Invalid("split", "a weight goes from 0 (no traffic) to 1000")
		}
		total += b.Weight
	}
	if total == 0 {
		return Invalid("split", "at least one service of the split needs a weight above 0")
	}
	return nil
}

// Matches reports whether a request path falls under the route's path.
func (r Route) Matches(path string) bool {
	return r.Path == "/" || path == r.Path || strings.HasPrefix(path, r.Path+"/")
}

// Route protocols.
const (
	ProtocolHTTP = "http"
	ProtocolTCP  = "tcp"
)

// TCP says the route passes a server port to a service (no HTTP).
func (r Route) TCP() bool { return r.Protocol == ProtocolTCP }

// normalizeTCP checks a tcp route: a port of the server and one service's
// port, nothing about domains.
func (r *Route) normalizeTCP() error {
	r.Host, r.Path = strings.TrimSpace(r.Host), strings.TrimSpace(r.Path)
	if r.Host != "" || (r.Path != "" && r.Path != "/") {
		return Invalid("host", "a tcp route has a port of the server, not a domain or a path")
	}
	r.Host, r.Path = "", ""
	if r.ListenPort < 1 || r.ListenPort > 65535 {
		return Invalid("listenPort", "the port of the server people connect to, from 1 to 65535")
	}
	r.Service = strings.TrimSpace(r.Service)
	switch {
	case r.Panel || r.App != "" || len(r.Split) > 0:
		return Invalid("service", "a tcp route goes to one service")
	case r.Service == "":
		return Invalid("service", "choose the service this route goes to")
	case r.Port < 1 || r.Port > 65535:
		return Invalid("port", "the service's port, from 1 to 65535")
	case r.StripPath:
		return Invalid("stripPath", "a tcp route has no path")
	}
	r.TLS = ""
	return nil
}

// TCPPath is what a tcp route keeps in place of a path, so no two routes
// take the same port of the server.
func TCPPath(port int) string { return "tcp:" + strconv.Itoa(port) }
