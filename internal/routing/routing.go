// Package routing sends web requests for a route's host and path to an
// application or to a public app, through llmflow's own HTTP server. Every
// other request goes on to llmflow.
package routing

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"llmflow/internal/domain"
	"llmflow/internal/events"
)

// Source lists every route on the server.
type Source interface {
	Routes(ctx context.Context, workspaceID string) ([]domain.Route, error)
}

// Dialer connects to a port inside one of a service's ready replicas.
type Dialer interface {
	DialService(ctx context.Context, workspaceID, name string, port int) (net.Conn, error)
}

// NoServices is the Dialer when containers are unavailable.
type NoServices struct{}

// DialService always fails.
func (NoServices) DialService(context.Context, string, string, int) (net.Conn, error) {
	return nil, errors.New("applications need containers, which are unavailable on this server")
}

// Router matches requests against the routes. Its zero routes match nothing.
type Router struct {
	src  Source
	dial Dialer
	log  *slog.Logger

	mu      sync.RWMutex
	routes  []domain.Route
	proxies map[domain.Route]*httputil.ReverseProxy // kept while the route is unchanged
	tls     TLSOptions                              // public listeners and certificates

	events *events.Recorder // certificate events (nil records nothing)

	// AppPage answers with an app's page for an address under its route
	// (the frontend's page, told which app and base path). Set once, before
	// serving; without it a route to an app redirects to /apps/<id>.
	AppPage func(w http.ResponseWriter, req *http.Request, appID, base string)
}

// New builds a router; call Reload to load the routes.
func New(src Source, dial Dialer, log *slog.Logger) *Router {
	return &Router{src: src, dial: dial, log: log}
}

// Reload reads the routes again; call it after a route changes.
func (r *Router) Reload(ctx context.Context) error {
	list, err := r.src.Routes(ctx, "")
	if err != nil {
		return err
	}
	// Routes for a host come before host-less ones, longer paths first.
	sort.SliceStable(list, func(i, j int) bool {
		if (list[i].Host != "") != (list[j].Host != "") {
			return list[i].Host != ""
		}
		return len(list[i].Path) > len(list[j].Path)
	})
	r.mu.Lock()
	keep := map[domain.Route]*httputil.ReverseProxy{}
	for _, rt := range list {
		if p := r.proxies[rt]; p != nil {
			keep[rt] = p
		}
	}
	for rt, p := range r.proxies {
		if keep[rt] == nil {
			p.Transport.(*http.Transport).CloseIdleConnections()
		}
	}
	r.routes, r.proxies = list, keep
	certs, hosts := r.tls.ACME, r.autoHosts()
	r.mu.Unlock()
	if certs != nil {
		certs.SetHosts(hosts)
	}
	return nil
}

// Match finds the route for a request host and path.
func (r *Router) Match(host, path string) (domain.Route, bool) {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, rt := range r.routes {
		if (rt.Host == "" || rt.Host == host) && rt.Matches(path) {
			return rt, true
		}
	}
	return domain.Route{}, false
}

// Wrap serves matched requests and passes the rest to next.
func (r *Router) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		rt, ok := r.Match(req.Host, req.URL.Path)
		if !ok {
			next.ServeHTTP(w, req)
			return
		}
		// A name llmflow's own pages answer at is never handed to a
		// workspace's route: whoever opened it would be signing in to
		// somebody else's application.
		if rt.Host != "" && rt.WorkspaceID != domain.SystemWorkspaceID && r.PanelHost(rt.Host) {
			next.ServeHTTP(w, req)
			return
		}
		if rt.Panel { // llmflow itself answers on this domain
			next.ServeHTTP(w, req)
			return
		}
		if rt.App != "" {
			r.serveApp(w, req, rt, next)
			return
		}
		r.proxyFor(rt).ServeHTTP(w, req)
	})
}

// proxyFor returns the route's proxy, built once so connections to the
// application are reused.
func (r *Router) proxyFor(rt domain.Route) http.Handler {
	r.mu.RLock()
	p := r.proxies[rt]
	r.mu.RUnlock()
	if p != nil {
		return p
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if p = r.proxies[rt]; p == nil {
		p = r.proxy(rt)
		if r.proxies == nil {
			r.proxies = map[domain.Route]*httputil.ReverseProxy{}
		}
		r.proxies[rt] = p
	}
	return p
}

// serveApp shows the app at the route's own address: its data and the shared
// assets go to llmflow as they are, any other API path does not exist there,
// and every other address under the route gets the app's page (AppPage), with
// the route's address left in the browser.
func (r *Router) serveApp(w http.ResponseWriter, req *http.Request, rt domain.Route, next http.Handler) {
	if rt.AppID == "" { // the app was deleted
		http.NotFound(w, req)
		return
	}
	p := req.URL.Path
	switch {
	case appPath(rt.AppID, p):
		next.ServeHTTP(w, req)
	case p == "/api" || strings.HasPrefix(p, "/api/"):
		http.NotFound(w, req)
	case r.AppPage != nil:
		r.AppPage(w, req, rt.AppID, rt.Path)
	default:
		http.Redirect(w, req, "/apps/"+rt.AppID, http.StatusFound)
	}
}

// SessionCookie is the cookie of llmflow's own sign-in. A person signed in
// to the panel who opens an application on the same address sends it along;
// the application must never see it.
const SessionCookie = "llmflow_session"

func dropSessionCookie(req *http.Request) {
	cookies := req.Cookies()
	if len(cookies) == 0 {
		return
	}
	req.Header.Del("Cookie")
	for _, c := range cookies {
		if c.Name != SessionCookie {
			req.AddCookie(c)
		}
	}
}

// OwnHost reports whether host is a name this machine has without any
// configuration: an IP address, localhost or the machine's hostname. Those
// reach llmflow's panel, so no workspace can take them for a route.
func OwnHost(host string) bool {
	host = normHost(host)
	if host == "" {
		return false
	}
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return true
	}
	if name, err := os.Hostname(); err == nil && name != "" {
		name = strings.ToLower(name)
		short, _, _ := strings.Cut(name, ".")
		if host == name || strings.HasPrefix(host, short+".") {
			return true
		}
	}
	return false
}

// PanelHost reports whether llmflow's own pages answer at host: a name of
// the machine itself, public_host, or the name of the DNS certificate.
func (r *Router) PanelHost(host string) bool {
	host = normHost(host)
	if OwnHost(host) {
		return true
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.ui(host)
}

func (r *Router) proxy(rt domain.Route) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme, pr.Out.URL.Host = "http", rt.Service
			if rt.StripPath && rt.Path != "/" {
				pr.Out.URL.Path = "/" + strings.TrimPrefix(strings.TrimPrefix(pr.In.URL.Path, rt.Path), "/")
				pr.Out.URL.RawPath = ""
			}
			pr.Out.Host = pr.In.Host
			pr.SetXForwarded()
			dropSessionCookie(pr.Out)
		},
		ModifyResponse: func(res *http.Response) error {
			// An application never sets llmflow's own session cookie.
			if cookies := res.Header.Values("Set-Cookie"); len(cookies) > 0 {
				res.Header.Del("Set-Cookie")
				for _, c := range cookies {
					if !strings.HasPrefix(strings.TrimSpace(c), SessionCookie+"=") {
						res.Header.Add("Set-Cookie", c)
					}
				}
			}
			// A route without a domain is served from llmflow's own origin.
			// The sandbox gives its pages an origin of their own, so their
			// scripts cannot act as the signed-in person who opens them. An
			// application that needs a real origin gets a domain.
			if rt.Host == "" {
				res.Header.Set("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-popups allow-modals allow-downloads")
			}
			return nil
		},
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return r.dial.DialService(ctx, rt.WorkspaceID, rt.Service, rt.Port)
			},
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       60 * time.Second,
			ResponseHeaderTimeout: 2 * time.Minute,
		},
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
			r.log.Warn("route", "route", rt.Name, "error", err)
			http.Error(w, "The application behind this address is not answering. Its owner can check it on llmflow's Infrastructure page.", http.StatusBadGateway)
		},
	}
}
