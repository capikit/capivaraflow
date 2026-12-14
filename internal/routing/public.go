package routing

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"strings"

	"golang.org/x/crypto/acme"

	"llmflow/internal/domain"
)

// TLSOptions configures the public listeners (http_addr and https_addr).
type TLSOptions struct {
	// Manual serves llmflow's own certificate (tls.cert_file); nil without one.
	Manual func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	// ACME issues certificates for routes with tls auto; nil when automatic
	// HTTPS is off.
	ACME *Certs
	// UIHost is llmflow's own domain on the public listeners; empty keeps
	// llmflow's pages off them (they stay on address:port).
	UIHost string
	// HTTPS reports whether the public HTTPS listener runs, and HTTPSPort is
	// its port (443 leaves it out of redirects).
	HTTPS     bool
	HTTPSPort string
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
// with tls auto and llmflow's public host. Called with r.mu held.
func (r *Router) autoHosts() []string {
	seen := map[string]bool{}
	var out []string
	add := func(h string) {
		if h != "" && !seen[h] && !r.manualCovers(h) {
			seen[h] = true
			out = append(out, h)
		}
	}
	add(r.tls.UIHost)
	for _, rt := range r.routes {
		if rt.TLSMode() == domain.TLSAuto {
			add(rt.Host)
		}
	}
	return out
}

// manualCovers reports whether llmflow's own certificate is valid for host;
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
// ACME certificate of an allowed host, else llmflow's own certificate. A
// name that no route or llmflow claims gets no certificate at all.
func (r *Router) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.RLock()
	o := r.tls
	host := normHost(hello.ServerName)
	mode, known := r.hostMode(host)
	covered := r.manualCovers(host)
	r.mu.RUnlock()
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

// hostMode tells whether host belongs to a route or to llmflow, and how its
// HTTPS is served. A host with several routes is auto unless they all say
// otherwise. Called with r.mu held.
func (r *Router) hostMode(host string) (string, bool) {
	if host == "" {
		return "", false
	}
	if host == r.tls.UIHost {
		return domain.TLSAuto, true
	}
	mode, known := "", false
	for _, rt := range r.routes {
		if rt.Host != host {
			continue
		}
		known = true
		if m := rt.TLSMode(); mode == "" || m == domain.TLSAuto || (m == domain.TLSManual && mode == domain.TLSOff) {
			mode = m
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
			return &domain.CertStatus{State: "error", Error: "llmflow has no certificate of its own (tls.cert_file)"}
		}
		if err := leaf.VerifyHostname(rt.Host); err != nil {
			return &domain.CertStatus{State: "error", Error: "llmflow's certificate does not cover " + rt.Host}
		}
		nb, na := leaf.NotBefore, leaf.NotAfter
		return &domain.CertStatus{State: "manual", Issuer: leaf.Issuer.CommonName, NotBefore: &nb, NotAfter: &na}
	}
	switch rt.TLSMode() {
	case domain.TLSOff:
		if rt.Host == "" {
			return nil
		}
		return &domain.CertStatus{State: "off"}
	case domain.TLSManual:
		return manual()
	}
	if leaf != nil && leaf.VerifyHostname(rt.Host) == nil {
		return manual()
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
// llmflow's own host go to next (llmflow's handler wrapped by the router);
// any other name gets 404, so llmflow's pages are not reachable under a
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
		// Redirect only when the HTTPS listener can present a certificate
		// for the host; otherwise the visitor would get a TLS error.
		https := r.tls.HTTPS && (mode == domain.TLSAuto && r.tls.ACME != nil || r.tls.Manual != nil)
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
// llmflow's host, a route, or an asset an app route needs.
func (r *Router) publicAllowed(req *http.Request) bool {
	host := normHost(req.Host)
	r.mu.RLock()
	defer r.mu.RUnlock()
	if host == "" {
		return false
	}
	if host == r.tls.UIHost {
		return true
	}
	for _, rt := range r.routes {
		if rt.Host != host {
			continue
		}
		if rt.Matches(req.URL.Path) || (rt.App != "" && appPath(rt.App, req.URL.Path)) {
			return true
		}
	}
	return false
}

// appPath reports whether p is one llmflow serves itself for an app route:
// the app page, its data API and the shared assets.
func appPath(slug, p string) bool {
	page := "/apps/" + slug
	return p == page || strings.HasPrefix(p, page+"/") || strings.HasPrefix(p, "/api/v1/apps/"+slug+"/") ||
		p == "/api/v1/apps/"+slug || strings.HasPrefix(p, "/_app/") || p == "/favicon.svg"
}

// PublicTLSConfig is the TLS configuration of the public HTTPS listener; it
// offers the TLS-ALPN-01 protocol so the CA can validate on port 443 alone.
func (r *Router) PublicTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: r.GetCertificate,
		NextProtos:     []string{"h2", "http/1.1", acme.ALPNProto},
	}
}
