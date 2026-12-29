// Package routing sends web requests for a route's host and path to an
// application or to a public app, through capivaraflow's own HTTP server. Every
// other request goes on to capivaraflow.
package routing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/http/httputil"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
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
	return nil, errors.New("this server cannot run containers now")
}

// Router matches requests against the routes. Its zero routes match nothing.
type Router struct {
	src  Source
	dial Dialer
	log  *slog.Logger

	reloading sync.Mutex // one Reload at a time

	mu      sync.RWMutex
	routes  []domain.Route
	kept    map[string]bool                   // the names of domains that lead nowhere yet
	proxies map[string]*httputil.ReverseProxy // by routeKey: kept while the route is unchanged
	tls     TLSOptions                        // public listeners and certificates

	// tcp routes and their open ports (tcp.go).
	tcpRoutes []domain.Route
	tcp       map[int]*tcpListener // by the server's port
	tcpHost   string
	tcpPorts  TCPPorts
	tcpCtx    context.Context

	guard  Guard            // the workspaces' firewalls (nil lets everything through)
	events *events.Recorder // certificate events (nil records nothing)
	access *AccessLog       // every request of a route (nil records nothing)

	// AppPage answers with an app's page for an address of the app (the
	// frontend's page, told which app and the path of the domain it is at).
	// Set once, before serving; without it a route to an app redirects to
	// /apps/<id>.
	AppPage func(w http.ResponseWriter, req *http.Request, appID, base string)
}

// Guard says whether a connection to a workspace's route is refused by the
// workspace's firewalls (internal/firewall): visitor is who asks, peer the
// other end of the connection itself.
type Guard interface {
	Refuses(workspace, route, visitor, peer string) bool
}

// UseGuard sets the firewalls. Call it before serving.
func (r *Router) UseGuard(g Guard) {
	r.mu.Lock()
	r.guard = g
	r.mu.Unlock()
}

// refused asks the firewalls about a request of a route: as the path of the
// domain it goes to and, when a program could read a longer one in what was
// asked, as that one too.
func (r *Router) refused(rt domain.Route, asked, visitor, peer string) bool {
	r.mu.RLock()
	g, also := r.guard, ""
	if g != nil && !rt.TCP() {
		also = r.alike(rt, asked)
	}
	r.mu.RUnlock()
	if g == nil {
		return false
	}
	if peer == "" {
		peer = visitor
	}
	return g.Refuses(rt.WorkspaceID, rt.Name, visitor, peer) || (also != "" && g.Refuses(rt.WorkspaceID, also, visitor, peer))
}

// alike names the longer path of rt's domain that some programs read in what
// was asked ("": none). Called with r.mu held.
func (r *Router) alike(rt domain.Route, asked string) string {
	read := ""
	for _, o := range r.routes { // longer paths first
		if len(o.Path) <= len(rt.Path) {
			break
		}
		if o.Host != rt.Host || o.WorkspaceID != rt.WorkspaceID {
			continue
		}
		if read == "" {
			read = loose(asked)
		}
		o.Path = strings.ToLower(o.Path)
		if o.Matches(read) {
			return o.Name
		}
	}
	return ""
}

// loose is a path as the least strict of programs reads it: with no
// difference for capital letters, a backslash in place of a slash, what is
// encoded twice, and without what follows a ";" or an empty character.
func loose(asked string) string {
	for range 3 {
		p, err := url.PathUnescape(asked)
		if err != nil || p == asked {
			break
		}
		asked = p
	}
	asked, _, _ = strings.Cut(asked, "\x00")
	parts := strings.Split(strings.ReplaceAll(strings.ToLower(asked), "\\", "/"), "/")
	for i, p := range parts {
		parts[i], _, _ = strings.Cut(p, ";")
	}
	return strings.Join(parts, "/")
}

// SetSource changes who lists the routes. Call it before serving.
func (r *Router) SetSource(src Source) {
	r.mu.Lock()
	r.src = src
	r.mu.Unlock()
}

// New builds a router; call Reload to load the routes.
func New(src Source, dial Dialer, log *slog.Logger) *Router {
	return &Router{src: src, dial: dial, log: log}
}

// SetDialer changes how services are reached. Call it before serving.
func (r *Router) SetDialer(d Dialer) {
	r.mu.Lock()
	r.dial = d
	r.mu.Unlock()
}

// Reload reads the routes again; call it after a route changes.
func (r *Router) Reload(ctx context.Context) error {
	r.reloading.Lock() // what was read last is what is served
	defer r.reloading.Unlock()
	r.mu.RLock()
	src := r.src
	r.mu.RUnlock()
	if src == nil {
		return nil
	}
	list, err := src.Routes(ctx, "")
	if err != nil {
		return err
	}
	var tcp []domain.Route
	web, kept := list[:0:0], map[string]bool{}
	for _, rt := range list {
		switch {
		case rt.TCP():
			tcp = append(tcp, rt)
		case rt.Nowhere:
			kept[rt.Host] = true
		default:
			web = append(web, rt)
		}
	}
	list = web
	// Longer paths first.
	sort.SliceStable(list, func(i, j int) bool { return len(list[i].Path) > len(list[j].Path) })
	r.mu.Lock()
	keep := map[string]*httputil.ReverseProxy{}
	for _, rt := range list {
		if p := r.proxies[routeKey(rt)]; p != nil {
			keep[routeKey(rt)] = p
		}
	}
	for rt, p := range r.proxies {
		if keep[rt] == nil {
			p.Transport.(transport).CloseIdleConnections()
		}
	}
	r.routes, r.kept, r.proxies, r.tcpRoutes = list, kept, keep, tcp
	certs, hosts := r.tls.ACME, r.autoHosts()
	r.mu.Unlock()
	r.syncTCP()
	if certs != nil {
		certs.SetHosts(hosts)
	}
	return nil
}

// Renew lets go of the connections kept to a workspace's applications, because
// a copy of one is about to stop: the next requests make new ones, and those
// in use close when their request ends.
func (r *Router) Renew(workspaceID string) {
	r.mu.Lock()
	var old []*httputil.ReverseProxy
	for _, rt := range r.routes {
		if p := r.proxies[routeKey(rt)]; p != nil && rt.WorkspaceID == workspaceID {
			old = append(old, p)
			delete(r.proxies, routeKey(rt))
		}
	}
	r.mu.Unlock()
	for _, p := range old {
		p.Transport.(transport).CloseIdleConnections()
	}
}

// routeKey tells routes apart by everything they hold, so a changed route
// gets a new proxy.
func routeKey(rt domain.Route) string {
	return fmt.Sprintf("%+v", rt)
}

// Match finds the route for a request host and path: a route for the name
// itself before a wildcard over its domain, then the longest path.
func (r *Router) Match(host, path string) (domain.Route, bool) {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.match(host, path)
}

// match is Match with r.mu held and host normalized. A domain that leads
// nowhere yet is the name itself all the same: no wildcard answers for it.
func (r *Router) match(host, path string) (domain.Route, bool) {
	for _, wild := range []bool{false, true} {
		if wild && r.kept[host] {
			break
		}
		for _, rt := range r.routes {
			if rt.Wildcard() == wild && rt.HostMatches(host) && rt.Matches(path) {
				return rt, true
			}
		}
	}
	return domain.Route{}, false
}

// RoutesOnly reports whether host is a name of a domain, where the panel does
// not answer: some route has it, or it leads nowhere yet, none of them is the
// panel's, and it is not one of capivaraflow's own names.
func (r *Router) RoutesOnly(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if OwnHost(host) {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.ui(host) {
		return false
	}
	has, panel := r.domainOf(host)
	return has && !panel
}

// domainOf reports whether a domain has the host, and whether it is the
// panel's. Called with r.mu held and host normalized.
func (r *Router) domainOf(host string) (has, panel bool) {
	if r.kept[host] {
		return true, false // a wildcard does not answer for it either
	}
	_, under, _ := strings.Cut(host, ".")
	has = r.kept["*."+under]
	for _, rt := range r.routes {
		if rt.HostMatches(host) {
			has, panel = true, panel || rt.Panel
		}
	}
	return has, panel
}

// Wrap serves matched requests and passes the rest to next.
func (r *Router) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		rt, ok := r.Match(req.Host, req.URL.Path)
		if !ok {
			// A name that only routes use has nothing of capivaraflow on it: a
			// path no route covers is not found, instead of showing the panel
			// (and its API) on the same origin as somebody's application.
			if r.RoutesOnly(req.Host) {
				http.NotFound(w, req)
				return
			}
			next.ServeHTTP(w, req)
			return
		}
		// A name capivaraflow's own pages answer at is never handed to a
		// workspace's route: whoever opened it would be signing in to
		// somebody else's application.
		if rt.WorkspaceID != domain.SystemWorkspaceID && r.PanelHost(req.Host) {
			next.ServeHTTP(w, req)
			return
		}
		if rt.Panel { // capivaraflow itself answers on this domain
			next.ServeHTTP(w, req)
			return
		}
		r.logged(rt, w, req, func(w http.ResponseWriter, req *http.Request) {
			// A check capivaraflow sends itself is nobody's visit: it has no
			// address of its own, so no firewall is asked (or counts it).
			if !quiet(req) && r.refused(rt, req.URL.Path, req.RemoteAddr, domain.Peer(req.Context())) {
				// Said plainly and with nothing of the application behind.
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			switch {
			case rt.Redirect != "":
				r.sendOn(w, req, rt)
			case rt.App != "":
				r.serveApp(w, req, rt, next)
			default:
				r.proxyFor(rt).ServeHTTP(w, req)
			}
		})
	})
}

// sendOn sends a visitor to the domain this one redirects to, with the path
// they asked for. The address begins with "//": the browser goes on by HTTPS
// or HTTP as it came, which only it knows when there is a proxy in front. The
// port stays when the other domain is also of this server. Browsers keep the
// answer for a day, so that a domain can still lead somewhere else later.
func (r *Router) sendOn(w http.ResponseWriter, req *http.Request, rt domain.Route) {
	to := rt.Redirect
	if _, port, err := net.SplitHostPort(req.Host); err == nil {
		r.mu.RLock()
		here, _ := r.domainOf(to)
		here = here || r.ui(to)
		r.mu.RUnlock()
		if here {
			to = net.JoinHostPort(to, port)
		}
	}
	w.Header().Set("Cache-Control", "max-age=86400")
	// 308 keeps the method and body, as when HTTP goes to HTTPS.
	http.Redirect(w, req, "//"+to+req.URL.RequestURI(), http.StatusPermanentRedirect)
}

// Circles reports whether the visitors that a domain sends to another one
// never arrive, because that one, or one after it, sends them back.
func (r *Router) Circles(rt domain.Route) bool {
	for range 20 {
		next, ok := r.Match(rt.Redirect, "/")
		if !ok || next.Redirect == "" {
			return false
		}
		rt = next
	}
	return true
}

// proxyFor returns the route's proxy, built once so connections to the
// application are reused.
func (r *Router) proxyFor(rt domain.Route) http.Handler {
	key := routeKey(rt)
	r.mu.RLock()
	p := r.proxies[key]
	r.mu.RUnlock()
	if p != nil {
		return p
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if p = r.proxies[key]; p == nil {
		p = r.proxy(rt)
		if r.proxies == nil {
			r.proxies = map[string]*httputil.ReverseProxy{}
		}
		r.proxies[key] = p
	}
	return p
}

// serveApp shows the app at the route's own address. All of it lives under the
// route's path, so that it stands beside others on one domain: its data
// (/menu/api/v1/apps/ID…) and the shared assets (/menu/_app/…) go to
// capivaraflow without that path, and so do signing in and out (an app for
// members asks for it right there: the panel's cookie belongs to another
// address and is not sent to this one). Any other API path does not exist there,
// and every other address under the route gets the app's page (AppPage), with
// the route's address left in the browser.
func (r *Router) serveApp(w http.ResponseWriter, req *http.Request, rt domain.Route, next http.Handler) {
	p := req.URL.Path
	// The app was deleted, or the path names one address and means another.
	if rt.AppID == "" || strings.Contains(p+"/", "/../") {
		http.NotFound(w, req)
		return
	}
	req = req.WithContext(context.WithValue(req.Context(), appBaseKey{}, rt.Path)) // a copy: the log writes the address as it was asked
	if rt.Path != "/" {
		p = "/" + strings.Trim(strings.TrimPrefix(domain.CleanPath(p), rt.Path), "/")
		asked := *req.URL
		asked.Path, asked.RawPath = p, ""
		req.URL = &asked
	}
	// The panel's address of the app also works on a domain that is all its.
	page := "/apps/" + rt.AppID + "/"
	panel := rt.Path == "/" && strings.HasPrefix(p+"/", page)
	switch {
	case panel && strings.HasPrefix(p+"/", page+"edit/"):
		// The editor is part of the panel, which does not exist here: the
		// address shows the app instead of an editor that cannot load.
		http.Redirect(w, req, "/", http.StatusFound)
	case panel, appFile(rt.AppID, p), p == "/api/v1/auth/login", p == "/api/v1/auth/logout":
		next.ServeHTTP(w, req)
	case p == "/api" || strings.HasPrefix(p, "/api/"):
		http.NotFound(w, req)
	case r.AppPage != nil:
		r.AppPage(w, req, rt.AppID, rt.Path)
	default:
		http.Redirect(w, req, "/apps/"+rt.AppID, http.StatusFound)
	}
}

type appBaseKey struct{}

// AppBase is the path an app is under at the domain a request for it came
// through, "/" when the domain is all its, or false when it came through
// capivaraflow's own address (/apps/<id>).
func AppBase(ctx context.Context) (string, bool) {
	base, ok := ctx.Value(appBaseKey{}).(string)
	return base, ok
}

// appFile reports whether p is one capivaraflow serves itself for an app's
// page: its data, uploaded pictures and the interface's own files.
func appFile(id, p string) bool {
	return strings.HasPrefix(p+"/", "/api/v1/apps/"+id+"/") || strings.HasPrefix(p, "/api/v1/media/") ||
		strings.HasPrefix(p, "/_app/") || p == "/favicon.svg"
}

// SessionCookie is the cookie of capivaraflow's own sign-in, and AppLinkCookie
// begins the name of the one that keeps a personal link to an app. A person who
// opens an application on the same domain as the panel or as such an app sends
// them along; the application must never see them.
const (
	SessionCookie = "capivaraflow_session"
	AppLinkCookie = "capi_app_"
)

func ownCookie(name string) bool {
	return name == SessionCookie || strings.HasPrefix(name, AppLinkCookie)
}

func dropOwnCookies(req *http.Request) {
	cookies := req.Cookies()
	if len(cookies) == 0 {
		return
	}
	req.Header.Del("Cookie")
	for _, c := range cookies {
		if !ownCookie(c.Name) {
			req.AddCookie(c)
		}
	}
}

// OwnHost reports whether host is a name this machine has without any
// configuration: an IP address, localhost or the machine's hostname. Those
// reach capivaraflow's panel, so no workspace can take them for a route.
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

// PanelHost reports whether capivaraflow's own pages answer at host: a name of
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

// pick chooses one of a route's services by weight; its index names the
// connection pool the request goes through.
func pick(backends []domain.RouteBackend, n int) int {
	total := 0
	for _, b := range backends {
		total += b.Weight
	}
	if total <= 0 || len(backends) < 2 {
		return 0
	}
	n %= total
	for i, b := range backends {
		if n < b.Weight {
			return i
		}
		n -= b.Weight
	}
	return len(backends) - 1
}

// transport asks again when the copy it reached went away (it crashed, say)
// without a byte of an answer: another copy may give it. Only what changes
// nothing is asked twice.
type transport struct{ *http.Transport }

func (t transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if (req.Method != http.MethodGet && req.Method != http.MethodHead) || (req.Body != nil && req.Body != http.NoBody) {
		return t.Transport.RoundTrip(req)
	}
	for try := 1; ; try++ {
		var began atomic.Bool
		res, err := t.Transport.RoundTrip(req.WithContext(httptrace.WithClientTrace(req.Context(),
			&httptrace.ClientTrace{GotFirstResponseByte: func() { began.Store(true) }})))
		if err == nil || try == 3 || began.Load() || !wentAway(err) {
			return res, err
		}
	}
}

// wentAway tells an application that ended its connection from one that is
// slow or refuses.
func wentAway(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}

// pathFor is the path a container is asked for. One that names an address
// and means another (/a/../b) goes on as the one it means, which is where
// the domain sent it.
func pathFor(rt domain.Route, asked string) string {
	if p := asked + "/"; strings.Contains(p, "/../") || strings.Contains(p, "/./") {
		asked = domain.CleanPath(asked)
	}
	if !rt.StripPath || rt.Path == "/" {
		return asked
	}
	rest, ok := strings.CutPrefix(asked, rt.Path)
	if !ok { // //api/orders
		rest = strings.TrimPrefix(domain.CleanPath(asked), rt.Path)
	}
	return "/" + strings.TrimPrefix(rest, "/")
}

func (r *Router) proxy(rt domain.Route) *httputil.ReverseProxy {
	backends := rt.Backends()
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			// The outgoing host is the backend's index ("b1"): the transport
			// dials that service, with one pool of connections for each.
			i := pick(backends, rand.IntN(1<<30))
			pr.Out.URL.Scheme, pr.Out.URL.Host = "http", "b"+strconv.Itoa(i)
			noteService(pr.In, backends[i].Service)
			if p := pathFor(rt, pr.In.URL.Path); p != pr.In.URL.Path {
				pr.Out.URL.Path, pr.Out.URL.RawPath = p, ""
			}
			pr.Out.Host = pr.In.Host
			pr.SetXForwarded()
			dropOwnCookies(pr.Out)
		},
		ModifyResponse: func(res *http.Response) error {
			// An application never sets capivaraflow's own cookies.
			if cookies := res.Header.Values("Set-Cookie"); len(cookies) > 0 {
				res.Header.Del("Set-Cookie")
				for _, c := range cookies {
					if name, _, _ := strings.Cut(c, "="); !ownCookie(strings.TrimSpace(name)) {
						res.Header.Add("Set-Cookie", c)
					}
				}
			}
			return nil
		},
		Transport: transport{&http.Transport{
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				host, _, _ := net.SplitHostPort(addr)
				i, err := strconv.Atoi(strings.TrimPrefix(host, "b"))
				if err != nil || i < 0 || i >= len(backends) {
					return nil, errors.New("no service for " + addr)
				}
				b := backends[i]
				r.mu.RLock()
				d := r.dial
				r.mu.RUnlock()
				return d.DialService(ctx, rt.WorkspaceID, b.Service, b.Port)
			},
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       60 * time.Second,
			ResponseHeaderTimeout: 2 * time.Minute,
		}},
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
			r.log.Warn("domain", "domain", rt.Name, "error", err)
			http.Error(w, "The program behind this address is not answering. Its owner can see why on capivaraflow's Infrastructure page.", http.StatusBadGateway)
		},
	}
}
