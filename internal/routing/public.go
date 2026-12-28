package routing

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"

	"github.com/mholt/acmez/v3"

	"capivaraflow/internal/domain"
)

// TLSOptions configures the public listeners (http_addr and https_addr).
type TLSOptions struct {
	// Manual serves capivaraflow's own certificate (tls.cert_file); nil without one.
	Manual func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	// ACME issues certificates for routes with tls auto; nil when automatic
	// HTTPS is off.
	ACME *Certs
	// Private is the certificate proved through DNS for a name on a private
	// network and the names right under it; nil without one. Its name is
	// also one capivaraflow's own pages answer at.
	Private PrivateCerts
	// UIHost is capivaraflow's own domain on the public listeners while no
	// domain leads to the panel; empty keeps capivaraflow's pages off them
	// (they stay on address:port).
	UIHost string
	// HTTPS reports whether the public HTTPS listener runs, and HTTPSPort is
	// its port (443 leaves it out of redirects).
	HTTPS     bool
	HTTPSPort string
}

// PrivateCerts is the wildcard certificate kept by internal/dnscert.
type PrivateCerts interface {
	Domain() string
	Covers(host string) bool
	Ready() bool
	GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error)
	CertStatus() domain.CertStatus
}

// private reports whether the DNS certificate is the one for host. Called
// with r.mu held.
func (r *Router) private(host string) bool {
	return r.tls.Private != nil && r.tls.Private.Covers(host)
}

// ui reports whether host is one capivaraflow's own pages answer at on the
// public listeners. Called with r.mu held.
func (r *Router) ui(host string) bool {
	return host != "" && (slices.Contains(r.panelDomains(), host) || (r.tls.Private != nil && host == r.tls.Private.Domain()))
}

// panelDomains are the domains people open the panel at: those that lead to
// it now, or public_host while none does. Called with r.mu held.
func (r *Router) panelDomains() []string {
	var out []string
	for _, rt := range r.routes {
		if h := normHost(rt.Host); rt.Panel && h != "" && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	if len(out) == 0 && r.tls.UIHost != "" {
		out = append(out, r.tls.UIHost)
	}
	return out
}

// PanelDomain is the domain people open the panel at, "" without one.
func (r *Router) PanelDomain() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if own := r.panelDomains(); len(own) > 0 {
		return own[0]
	}
	return ""
}

// PanelNames are the addresses capivaraflow's own pages answer at on the
// public listeners: the panel's own domain and the DNS certificate's name.
func (r *Router) PanelNames() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := r.panelDomains()
	if r.tls.Private != nil {
		if d := normHost(r.tls.Private.Domain()); d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// SetHTTPS records that the public HTTPS listener runs on port, for
// redirects, when it was started after SetTLS.
func (r *Router) SetHTTPS(port string) {
	r.mu.Lock()
	r.tls.HTTPS, r.tls.HTTPSPort = true, port
	r.mu.Unlock()
}

// SetTLS configures certificates and the public listeners. Call it before
// Reload so the allowed hosts are known from the start.
func (r *Router) SetTLS(o TLSOptions) {
	o.UIHost = normHost(o.UIHost)
	if o.ACME != nil {
		o.ACME.OnResult(r.certResult)
	}
	r.mu.Lock()
	r.tls = o
	r.mu.Unlock()
}

// autoHosts are the hosts allowed to get an ACME certificate: every route
// with tls auto and capivaraflow's public host. Called with r.mu held.
func (r *Router) autoHosts() []string {
	seen := map[string]bool{}
	var out []string
	add := func(h string) {
		if h != "" && !seen[h] && !r.manualCovers(h) && !r.private(h) {
			seen[h] = true
			out = append(out, h)
		}
	}
	for _, h := range r.panelDomains() {
		add(h)
	}
	for _, rt := range r.routes {
		// A wildcard needs a certificate proved through DNS, and no
		// authority signs .localhost: neither is asked for one.
		if rt.TLSMode() == domain.TLSAuto && !rt.Wildcard() && !rt.Local() {
			add(rt.Host)
		}
	}
	return out
}

// manualCovers reports whether capivaraflow's own certificate is valid for host;
// it is then preferred over requesting one.
func (r *Router) manualCovers(host string) bool {
	leaf := r.manualLeaf()
	return leaf != nil && leaf.VerifyHostname(host) == nil
}

func (r *Router) manualLeaf() *x509.Certificate {
	if r.tls.Manual == nil {
		return nil
	}
	c, err := r.tls.Manual(&tls.ClientHelloInfo{})
	if err != nil || c == nil || c.Leaf == nil {
		return nil
	}
	return c.Leaf
}

// GetCertificate picks the certificate for a public HTTPS handshake: the
// ACME certificate of an allowed host, else capivaraflow's own certificate. A
// name that no route or capivaraflow claims gets no certificate at all.
func (r *Router) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.RLock()
	o := r.tls
	host := normHost(hello.ServerName)
	mode, known := r.hostMode(host)
	covered := r.manualCovers(host)
	private := !covered && r.private(host) && mode != domain.TLSManual
	r.mu.RUnlock()
	if private && !isChallenge(hello) {
		return o.Private.GetCertificate(hello)
	}
	if o.ACME != nil && (isChallenge(hello) || (known && mode == domain.TLSAuto && !covered)) {
		return o.ACME.GetCertificate(hello)
	}
	if o.Manual != nil {
		return o.Manual(hello)
	}
	if !known {
		return nil, errors.New("no route for this name")
	}
	return nil, errors.New("no certificate for this name: set acme.enabled or tls.cert_file")
}

// hostMode tells whether host belongs to a route or to capivaraflow, and how its
// HTTPS is served. A host with several routes is auto unless they all say
// otherwise. Called with r.mu held.
func (r *Router) hostMode(host string) (string, bool) {
	if host == "" {
		return "", false
	}
	if r.ui(host) {
		return domain.TLSAuto, true
	}
	mode, known := "", false
	for _, wild := range []bool{false, true} {
		for _, rt := range r.routes {
			if rt.Wildcard() != wild || !rt.HostMatches(host) {
				continue
			}
			known = true
			m := rt.TLSMode()
			// A name under a wildcard has HTTPS only when capivaraflow's own
			// certificate or the DNS certificate covers it.
			if wild && m == domain.TLSAuto && !r.manualCovers(host) && !r.private(host) {
				m = domain.TLSOff
			}
			if mode == "" || m == domain.TLSAuto || (m == domain.TLSManual && mode == domain.TLSOff) {
				mode = m
			}
		}
		if known {
			return mode, true
		}
	}
	return mode, known
}

// TLSStatus is the HTTPS state of a route for the API.
func (r *Router) TLSStatus(rt domain.Route) *domain.CertStatus {
	r.mu.RLock()
	o := r.tls
	leaf := r.manualLeaf()
	r.mu.RUnlock()
	manual := func() *domain.CertStatus {
		if leaf == nil {
			return &domain.CertStatus{State: "error", Error: "capivaraflow has no certificate of its own (tls.cert_file)"}
		}
		if err := leaf.VerifyHostname(rt.Host); err != nil {
			return &domain.CertStatus{State: "error", Error: "capivaraflow's certificate does not cover " + rt.Host}
		}
		nb, na := leaf.NotBefore, leaf.NotAfter
		return &domain.CertStatus{State: "manual", Issuer: leaf.Issuer.CommonName, NotBefore: &nb, NotAfter: &na}
	}
	switch rt.TLSMode() {
	case domain.TLSOff:
		return &domain.CertStatus{State: "off"}
	case domain.TLSManual:
		return manual()
	}
	if leaf != nil && leaf.VerifyHostname(rt.Host) == nil {
		return manual()
	}
	if o.Private != nil && o.Private.Covers(rt.Host) {
		st := o.Private.CertStatus()
		return &st
	}
	if rt.Wildcard() {
		return &domain.CertStatus{State: "error", Error: "a wildcard is served over HTTPS with a certificate proved through DNS (dns_cert) or capivaraflow's own (tls.cert_file) covering it; until then it answers on plain HTTP"}
	}
	if o.ACME == nil {
		return &domain.CertStatus{State: "disabled"}
	}
	if st, ok := o.ACME.Status(rt.Host); ok {
		return &st
	}
	return &domain.CertStatus{State: "pending"}
}

// PublicHTTPS serves the public HTTPS listener: requests for route hosts and
// capivaraflow's own host go to next (capivaraflow's handler wrapped by the router);
// any other name gets 404, so capivaraflow's pages are not reachable under a
// route's domain or an unknown one.
func (r *Router) PublicHTTPS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !r.publicAllowed(req) {
			http.NotFound(w, req)
			return
		}
		next.ServeHTTP(w, req)
	})
}

// PublicHTTP serves the public HTTP listener: ACME HTTP-01 challenges,
// redirects to HTTPS for hosts served over HTTPS, and routes with tls off.
func (r *Router) PublicHTTP(next http.Handler) http.Handler {
	serve := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !r.publicAllowed(req) {
			http.NotFound(w, req)
			return
		}
		r.mu.RLock()
		mode, _ := r.hostMode(normHost(req.Host))
		private := r.private(normHost(req.Host)) && r.tls.Private.Ready()
		// Redirect only when the HTTPS listener can present a certificate
		// for the host; otherwise the visitor would get a TLS error.
		https := r.tls.HTTPS && (mode == domain.TLSAuto && (r.tls.ACME != nil || private) || r.tls.Manual != nil)
		port := r.tls.HTTPSPort
		r.mu.RUnlock()
		if mode == domain.TLSOff || !https {
			next.ServeHTTP(w, req)
			return
		}
		host := normHost(req.Host)
		if port != "" && port != "443" {
			host = net.JoinHostPort(host, port)
		}
		// 308 keeps the method and body, so a form POST is not turned into a GET.
		http.Redirect(w, req, "https://"+host+req.URL.RequestURI(), http.StatusPermanentRedirect)
	})
	r.mu.RLock()
	certs := r.tls.ACME
	r.mu.RUnlock()
	if certs == nil {
		return serve
	}
	return certs.HTTPHandler(serve)
}

// publicAllowed reports whether a request on a public listener is for
// capivaraflow's host, a route, or an asset an app route needs.
func (r *Router) publicAllowed(req *http.Request) bool {
	host := normHost(req.Host)
	r.mu.RLock()
	defer r.mu.RUnlock()
	if host == "" {
		return false
	}
	if r.ui(host) {
		return true
	}
	for _, rt := range r.routes {
		if !rt.HostMatches(host) {
			continue
		}
		if rt.Matches(req.URL.Path) || (rt.AppID != "" && appPath(rt.AppID, req.URL.Path)) {
			return true
		}
	}
	return false
}

// appPath reports whether p is one capivaraflow serves itself for an app route:
// the app page, its data API, uploaded pictures and the shared assets.
func appPath(id, p string) bool {
	page := "/apps/" + id
	return p == page || strings.HasPrefix(p, page+"/") || strings.HasPrefix(p, "/api/v1/apps/"+id+"/") ||
		p == "/api/v1/apps/"+id || strings.HasPrefix(p, "/api/v1/media/") || strings.HasPrefix(p, "/_app/") || p == "/favicon.svg"
}

// PublicTLSConfig is the TLS configuration of the public HTTPS listener; it
// offers the TLS-ALPN-01 protocol so the CA can validate on port 443 alone.
func (r *Router) PublicTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: r.GetCertificate,
		NextProtos:     []string{"h2", "http/1.1", acmez.ACMETLS1Protocol},
	}
}
