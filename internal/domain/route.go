package domain

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Route sends web requests for a host and path to an application (a
// service's container port) or to a public app, served by llmflow's own
// HTTP server. A Kubernetes Ingress rule, simplified.
type Route struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId"`
	Name        string `json:"name"`
	// Host is the domain the request asks for (shop.example.com); empty
	// matches any host, and then Path must not overlap llmflow's own pages.
	Host string `json:"host,omitempty"`
	// Path is a prefix: /shop matches /shop and /shop/cart. Default "/".
	Path string `json:"path"`
	// Exactly one target: a service and one of its container ports, or an app.
	Service string `json:"service,omitempty"`
	Port    int    `json:"port,omitempty"`
	App     string `json:"app,omitempty"` // the app's name in its workspace (slug)
	// AppID is the app's id, which is its address (/apps/<id>); read from
	// the app each time, never stored with the route.
	AppID string `json:"appId,omitempty"`
	// Panel makes the route answer with llmflow's own panel: the domain the
	// instance is reached at. Only in the system workspace.
	Panel bool `json:"panel,omitempty"`
	// StripPath removes Path before passing the request to the service.
	StripPath bool `json:"stripPath,omitempty"`
	// TLS says how the route is served on the public listeners (http_addr,
	// https_addr): auto (a certificate from the ACME CA, the default for a
	// route with a host), manual (llmflow's own certificate, tls.cert_file) or
	// off (plain HTTP, no redirect). Routes without a host leave it empty:
	// they are served only beside llmflow itself.
	TLS       string    `json:"tls,omitempty"`
	CreatedBy string    `json:"createdBy,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Route TLS modes.
const (
	TLSAuto   = "auto"
	TLSManual = "manual"
	TLSOff    = "off"
)

// TLSMode is the route's effective TLS mode; routes saved before the field
// existed count as auto when they have a host.
func (r Route) TLSMode() string {
	switch {
	case r.Host == "":
		return TLSOff
	case r.TLS == "":
		return TLSAuto
	}
	return r.TLS
}

// CertStatus is the state of a route's HTTPS certificate, computed by the
// server (never stored with the route).
type CertStatus struct {
	// State: off (plain HTTP), manual (llmflow's own certificate), disabled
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

// ReservedPaths are llmflow's own first path segments; a route without a
// host cannot take them.
var ReservedPaths = []string{"api", "_app", "apps", "mcp", "webhook", "webhook-test", "login", "setup", "invite", "workflow",
	"project", "data", "infra", "settings", "executions", "credentials", "favicon.svg", "robots.txt"}

// Normalize fills defaults and validates.
func (r *Route) Normalize() error {
	r.Name = strings.ToLower(strings.TrimSpace(r.Name))
	if !serviceNameRe.MatchString(r.Name) {
		return Invalid("name", "use lowercase letters, digits and dashes (like shop or api-v2)")
	}
	r.Host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(r.Host)), ".")
	if r.Host != "" && !hostRe.MatchString(r.Host) {
		return Invalid("host", "use a domain name like shop.example.com, without http:// or a port")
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
	if r.Host == "" {
		if r.Path == "/" {
			return Invalid("host", "a route for every path needs a domain; without one, give a path like /shop")
		}
		first := strings.SplitN(strings.TrimPrefix(r.Path, "/"), "/", 2)[0]
		for _, p := range ReservedPaths {
			if first == p {
				return Invalid("path", fmt.Sprintf("/%s is used by llmflow; pick another path or set a domain", p))
			}
		}
	}
	r.TLS = strings.ToLower(strings.TrimSpace(r.TLS))
	switch {
	case r.Host == "":
		r.TLS = "" // no domain, no certificate: served only beside llmflow
	case r.TLS == "":
		r.TLS = TLSAuto
	case r.TLS != TLSAuto && r.TLS != TLSManual && r.TLS != TLSOff:
		return Invalid("tls", "use auto (a certificate is requested for the domain), manual (llmflow's own certificate) or off")
	}
	r.Service = strings.TrimSpace(r.Service)
	r.App = strings.TrimSpace(r.App)
	switch {
	case r.Panel:
		if r.Host == "" || r.Path != "/" {
			return Invalid("host", "the panel's route needs a domain and takes all of it (path /)")
		}
		if r.Service != "" || r.App != "" {
			return Invalid("panel", "a route goes to the panel, to an application or to an app: choose one")
		}
		r.Port, r.StripPath = 0, false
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

// Matches reports whether a request path falls under the route's path.
func (r Route) Matches(path string) bool {
	return r.Path == "/" || path == r.Path || strings.HasPrefix(path, r.Path+"/")
}
