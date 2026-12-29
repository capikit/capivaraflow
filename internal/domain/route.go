package domain

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Route is one thing whoever receives visitors answers: requests for a host
// and path passed to a service, an app or the panel, or a port of the server
// passed whole to a service. Nobody writes one: they are read from the
// domains (one for each path) and from the containers that publish a port.
type Route struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId"`
	// Name says it to people: shop.example.com, shop.example.com/api, or
	// container/db for a published port.
	Name string `json:"name"`
	// Host is the domain the request asks for (shop.example.com).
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
	// Redirect is the domain visitors are sent to for good, with the path
	// they asked for (www.example.com to example.com).
	Redirect string `json:"redirect,omitempty"`
	// Nowhere is a domain kept for later: nothing answers at its name.
	Nowhere bool `json:"nowhere,omitempty"`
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

// CertStatus is the state of a domain's HTTPS certificate, computed by the
// server (never stored with it).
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

// CleanHost is a domain's name as it is kept: in small letters, with no dot
// at the end.
func CleanHost(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}

var hostRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Normalize fills defaults and validates.
func (r *Route) Normalize() error {
	r.Protocol = strings.ToLower(strings.TrimSpace(r.Protocol))
	switch r.Protocol {
	case "", ProtocolHTTP:
		r.Protocol = ""
		if r.ListenPort != 0 {
			return Invalid("publish", "a port of the server is published by a container; a domain has none")
		}
	case ProtocolTCP:
		return r.normalizeTCP()
	default:
		return Invalid("protocol", "use http or tcp")
	}
	r.Host = CleanHost(r.Host)
	// Every route has a domain of its own. A path on capivaraflow's own address
	// would share the panel's origin: the application's pages could act as
	// the signed-in person who opens them.
	if r.Host == "" {
		return Invalid("name", "a domain needs a name, like shop.example.com")
	}
	name := strings.TrimPrefix(r.Host, "*.")
	if !hostRe.MatchString(name) || strings.Contains(name, "*") {
		return Invalid("name", "use a domain name like shop.example.com or *.example.com, without http:// or a port")
	}
	if r.Wildcard() && !strings.Contains(name, ".") {
		return Invalid("name", "a wildcard covers names under a domain of yours, like *.example.com; name each local address (shop.localhost)")
	}
	r.Path = strings.TrimSpace(r.Path)
	if r.Path == "" {
		r.Path = "/"
	}
	if !strings.HasPrefix(r.Path, "/") || strings.ContainsAny(r.Path, "?#* ") {
		return Invalid("to", "a path starts with / and has no spaces, ? or #")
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
	case r.Redirect != "":
		r.Redirect = CleanHost(r.Redirect)
		if !hostRe.MatchString(r.Redirect) || !strings.Contains(r.Redirect, ".") {
			return Invalid("redirect", "write only the name of the domain visitors go to, like example.com, without https:// or a path")
		}
		if r.Redirect == r.Host {
			return Invalid("redirect", "a domain does not send its visitors to itself: write another one")
		}
	case r.Panel:
		if r.Path != "/" {
			return Invalid("to", "the panel takes all of its domain, not a path of it")
		}
		if r.Service != "" || r.App != "" || len(r.Split) > 0 {
			return Invalid("to", "a path leads to the panel, a container or an app: choose one")
		}
		r.Port, r.StripPath = 0, false
	case len(r.Split) > 0 && (r.Service != "" || r.App != ""):
		return Invalid("to", "a path shares its traffic between containers or leads to one thing")
	case len(r.Split) > 0:
		r.Port, r.App = 0, ""
	case r.Service != "" && r.App != "":
		return Invalid("to", "a path leads to a container or to an app, not both")
	case r.Service == "" && r.App == "":
		return Invalid("to", "say what it leads to")
	case r.Port < 0 || r.Port > 65535: // 0: the service's first
		return Invalid("to", "a port goes from 1 to 65535")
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
		return Invalid("to", "to share the traffic name two containers or more; for one, write only its name")
	}
	if len(r.Split) > 10 {
		return Invalid("to", "a path shares its traffic between 10 containers at most")
	}
	seen, total := map[string]bool{}, 0
	for i := range r.Split {
		b := &r.Split[i]
		b.Service = strings.TrimSpace(b.Service)
		if b.Service == "" {
			return Invalid("to", "each part of the traffic names its container")
		}
		key := fmt.Sprintf("%s:%d", b.Service, b.Port)
		if seen[key] {
			return Invalid("to", b.Service+" is there twice")
		}
		seen[key] = true
		if b.Port < 0 || b.Port > 65535 {
			return Invalid("to", "a port goes from 1 to 65535")
		}
		if b.Weight < 0 || b.Weight > 1000 {
			return Invalid("to", "a part of the traffic goes from 0 (none) to 1000")
		}
		total += b.Weight
	}
	if total == 0 {
		return Invalid("to", "at least one container needs a part above 0")
	}
	return nil
}

// Matches reports whether a request path falls under the route's path. It is
// read as the address it means: //shop and /a/../shop are /shop.
func (r Route) Matches(asked string) bool {
	if r.Path == "/" {
		return true
	}
	asked = CleanPath(asked)
	return asked == r.Path || strings.HasPrefix(asked, r.Path+"/")
}

// CleanPath is the address a request path means, with no "//", "/./" or
// "/../" in it; a slash at the end stays.
func CleanPath(asked string) string {
	clean := path.Clean("/" + asked)
	if strings.HasSuffix(asked, "/") && clean != "/" {
		clean += "/"
	}
	return clean
}

// Route protocols.
const (
	ProtocolHTTP = "http"
	ProtocolTCP  = "tcp"
)

// Door is what a visitor came in through: the domain, or the container that
// publishes the port. The log and the firewalls know a route by it.
func (r Route) Door() string {
	if r.TCP() {
		return r.Name
	}
	return r.Host
}

// ValidServiceName reports whether name may name a container or a service.
func ValidServiceName(name string) bool { return serviceNameRe.MatchString(name) }

// TCP says the route passes a server port to a service (no HTTP).
func (r Route) TCP() bool { return r.Protocol == ProtocolTCP }

// normalizeTCP checks a published port: one of the server and one of a
// container, nothing about domains.
func (r *Route) normalizeTCP() error {
	r.Host, r.Path, r.TLS = "", "", ""
	switch {
	case r.ListenPort < 1 || r.ListenPort > 65535 || r.Port < 1 || r.Port > 65535:
		return Invalid("publish", "a port goes from 1 to 65535")
	case r.Service == "" || r.Panel || r.App != "" || len(r.Split) > 0 || r.StripPath:
		return Invalid("publish", "a published port leads to one container")
	}
	return nil
}

// TCPPath is what the log of a published port has in place of a path.
func TCPPath(port int) string { return "tcp:" + strconv.Itoa(port) }
