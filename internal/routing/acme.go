package routing

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/caddyserver/certmagic"
	"github.com/mholt/acmez/v3"
	"github.com/mholt/acmez/v3/acme"
	"go.uber.org/zap"
	"golang.org/x/crypto/acme/autocert"

	"capivaraflow/internal/domain"
)

// LetsEncrypt is the default ACME directory; LetsEncryptStaging issues
// untrusted certificates with far higher rate limits, for trying things out.
const (
	LetsEncrypt        = "https://acme-v02.api.letsencrypt.org/directory"
	LetsEncryptStaging = "https://acme-staging-v02.api.letsencrypt.org/directory"
)

// Retry delays after a failed certificate request. Let's Encrypt allows only
// a few failed validations per domain per hour, so failures back off from a
// few minutes to half a day instead of retrying on every TLS handshake.
const (
	firstRetry = 5 * time.Minute
	maxRetry   = 12 * time.Hour
	recheck    = 12 * time.Hour
)

// ACMEConfig configures automatic certificates.
type ACMEConfig struct {
	Email     string            // contact for the CA account, optional
	Directory string            // ACME directory URL; empty uses Let's Encrypt
	Storage   certmagic.Storage // where the account key and certificates are kept
	// Old holds certificates kept by capivaraflow up to 0.1.74 (autocert's
	// format). They are taken into Storage, so nothing is requested again.
	Old autocert.Cache
	// HTTPAddr and HTTPSAddr are the public listeners the CA's questions
	// arrive at; an empty one leaves its kind of proof out.
	HTTPAddr, HTTPSAddr string
	Log                 *slog.Logger
	renewCheck          time.Duration // tests look more often
}

// Certs obtains and renews certificates from an ACME CA for exactly the
// hosts it is given (the routes with tls auto and capivaraflow's public host). A
// TLS handshake for any other name is refused before the CA is contacted, so
// nobody can make capivaraflow request certificates for arbitrary names.
// certmagic talks to the CA, keeps the certificates and renews them.
type Certs struct {
	cfg   *certmagic.Config
	cache *certmagic.Cache
	acme  *certmagic.ACMEIssuer
	old   autocert.Cache
	log   *slog.Logger
	now   func() time.Time

	mu     sync.Mutex
	hosts  map[string]bool
	status map[string]*hostState
	wake   chan struct{}

	// onResult hears of issued certificates and failures (see OnResult).
	onResult func(host string, err error)
}

type hostState struct {
	domain.CertStatus
	failures int
	next     time.Time // when the background loop looks at the host again
	renewing string    // why the last renewal failed; the certificate still serves
}

func init() { certmagic.UserAgent = "capivaraflow" }

// quietIssuer never asks at the terminal: certmagic does, for a contact
// address, when a certificate is requested without one in the foreground.
type quietIssuer struct{ *certmagic.ACMEIssuer }

func (q quietIssuer) PreCheck(ctx context.Context, names []string, _ bool) error {
	return q.ACMEIssuer.PreCheck(ctx, names, false)
}

// NewCerts builds the certificate manager. Nothing is requested until Run
// starts, after the public listeners are open.
func NewCerts(cfg ACMEConfig) *Certs {
	dir := cfg.Directory
	if dir == "" {
		dir = LetsEncrypt
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	c := &Certs{log: log, old: cfg.Old, now: time.Now, hosts: map[string]bool{}, status: map[string]*hostState{}, wake: make(chan struct{}, 1)}
	// certmagic's own log is left out: what matters arrives as events.
	quiet := zap.NewNop()
	var renewer *certmagic.Config
	c.cache = certmagic.NewCache(certmagic.CacheOptions{Logger: quiet, RenewCheckInterval: cfg.renewCheck,
		GetConfigForCert: func(certmagic.Certificate) (*certmagic.Config, error) { return renewer, nil }})
	base := certmagic.Config{Storage: cfg.Storage, Logger: quiet, OnEvent: c.event}
	renewer = certmagic.New(c.cache, base)
	httpHost, httpPort := listenerPort(cfg.HTTPAddr)
	httpsHost, httpsPort := listenerPort(cfg.HTTPSAddr)
	host := httpHost
	if cfg.HTTPAddr == "" {
		host = httpsHost
	}
	c.acme = certmagic.NewACMEIssuer(renewer, certmagic.ACMEIssuer{
		CA:    dir,
		Email: cfg.Email,
		// Turning automatic HTTPS on is the administrator accepting the CA's
		// subscriber agreement; docs/security.md says so.
		Agreed:     true,
		ListenHost: host, AltHTTPPort: httpPort, AltTLSALPNPort: httpsPort,
		DisableHTTPChallenge: cfg.HTTPAddr == "",
		// certmagic knows a single address for both proofs.
		DisableTLSALPNChallenge: cfg.HTTPSAddr == "" || httpsHost != host,
		Logger:                  quiet,
	})
	renewer.Issuers = []certmagic.Issuer{c.acme}
	c.cfg = certmagic.New(c.cache, base)
	c.cfg.Issuers = []certmagic.Issuer{quietIssuer{c.acme}}
	return c
}

func listenerPort(addr string) (string, int) {
	host, p, _ := net.SplitHostPort(addr)
	port, _ := net.LookupPort("tcp", p)
	return host, port
}

// event hears from certmagic. A name taken off the list is not asked for any
// more, not even by a renewal already waiting for its next try.
func (c *Certs) event(_ context.Context, name string, data map[string]any) error {
	host, _ := data["identifier"].(string)
	host = normHost(host)
	if name == "cert_obtaining" && !c.Allowed(host) {
		return certmagic.ErrNoRetry{Err: fmt.Errorf("no route with automatic HTTPS for %q", host)}
	}
	if renewal, _ := data["renewal"].(bool); !renewal {
		return nil // record tells of these
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.status[host]
	if st == nil {
		return nil
	}
	switch name {
	case "cert_failed":
		err, _ := data["error"].(error)
		if err == nil {
			err = errors.New("the certificate could not be renewed")
		}
		if st.renewing == "" { // once, not at every try
			c.log.Warn("acme: renewal", "host", host, "error", err)
			c.notify(host, errors.New(shortError(err)))
		}
		st.renewing = shortError(err)
	case "cert_obtained":
		st.renewing = ""
		c.log.Info("acme: certificate renewed", "host", host)
	}
	return nil
}

// SetHosts replaces the hosts allowed to get certificates.
func (c *Certs) SetHosts(hosts []string) {
	c.mu.Lock()
	next := map[string]bool{}
	for _, h := range hosts {
		if h = normHost(h); h != "" {
			next[h] = true
			if c.status[h] == nil {
				c.status[h] = &hostState{CertStatus: domain.CertStatus{State: "pending"}}
			}
		}
	}
	var gone []certmagic.SubjectIssuer
	for h := range c.status {
		if !next[h] {
			delete(c.status, h)
			gone = append(gone, certmagic.SubjectIssuer{Subject: h})
		}
	}
	c.hosts = next
	c.mu.Unlock()
	c.cache.RemoveManaged(gone) // their certificates are renewed no more
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Allowed reports whether host may get a certificate.
func (c *Certs) Allowed(host string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hosts[normHost(host)]
}

// GetCertificate serves the certificate of an allowed host. It never asks the
// CA: Run does, ahead of the visitors. TLS-ALPN-01 challenge handshakes from
// the CA go straight to certmagic, which answers only for domains it is
// validating.
func (c *Certs) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	if isChallenge(hello) {
		return c.cfg.GetCertificate(hello)
	}
	host := normHost(hello.ServerName)
	c.mu.Lock()
	st := c.status[host]
	if st == nil || !c.hosts[host] {
		c.mu.Unlock()
		return nil, fmt.Errorf("no route with automatic HTTPS for %q", host)
	}
	state, msg, next := st.State, st.Error, st.next
	c.mu.Unlock()
	switch state {
	case "error":
		return nil, fmt.Errorf("certificate for %s failed (%s); next try at %s", host, msg, next.Format(time.RFC3339))
	case "pending":
		return nil, fmt.Errorf("the certificate for %s is not ready yet", host)
	}
	return c.cfg.GetCertificate(hello)
}

// current is the certificate served for host, nil without one.
func (c *Certs) current(host string) *x509.Certificate {
	var leaf *x509.Certificate
	for _, cert := range c.cache.AllMatchingCertificates(host) {
		if l := cert.Leaf; l != nil && (leaf == nil || l.NotAfter.After(leaf.NotAfter)) {
			leaf = l
		}
	}
	return leaf
}

// request brings host's certificate from the storage or, without a valid one
// there, from the CA. One that is only due for renewal is served right away;
// certmagic renews it in the background.
func (c *Certs) request(ctx context.Context, host string) {
	rctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	leaf := c.current(host)
	var err error
	if leaf == nil || !c.now().Before(leaf.NotAfter) {
		leaf, err = c.bring(rctx, host)
	}
	if ctx.Err() != nil {
		return // the server is stopping
	}
	c.record(host, leaf, err)
}

func (c *Certs) bring(ctx context.Context, host string) (*x509.Certificate, error) {
	c.adopt(ctx, host)
	cert, err := c.cfg.CacheManagedCertificate(ctx, host)
	if err == nil && c.now().Before(cert.Leaf.NotAfter) {
		return cert.Leaf, nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		c.cache.RemoveManaged([]certmagic.SubjectIssuer{{Subject: host}}) // expired
		err = c.cfg.RenewCertSync(ctx, host, false)
	} else {
		err = c.cfg.ObtainCertSync(ctx, host)
	}
	if err != nil {
		return nil, err
	}
	if cert, err = c.cfg.CacheManagedCertificate(ctx, host); err != nil {
		return nil, err
	}
	return cert.Leaf, nil
}

// adopt takes a certificate kept by an earlier version into the storage. The
// old file stays, for going back to that version.
func (c *Certs) adopt(ctx context.Context, host string) {
	key, store := c.acme.IssuerKey(), c.cfg.Storage
	if c.old == nil || store.Exists(ctx, certmagic.StorageKeys.SiteCert(key, host)) {
		return
	}
	data, err := c.old.Get(ctx, host)
	if err != nil {
		return
	}
	kb, chain := pem.Decode(data)
	if kb == nil || !strings.Contains(kb.Type, "PRIVATE KEY") {
		return
	}
	keyPEM := pem.EncodeToMemory(kb)
	pair, err := tls.X509KeyPair(chain, keyPEM)
	if err != nil || pair.Leaf == nil || pair.Leaf.VerifyHostname(host) != nil || !c.now().Before(pair.Leaf.NotAfter) {
		return
	}
	meta, _ := json.Marshal(certmagic.CertificateResource{SANs: []string{host}, IssuerData: json.RawMessage("{}")})
	// The certificate goes last: it is what tells that all three are there.
	for _, f := range []struct {
		name string
		data []byte
	}{{certmagic.StorageKeys.SitePrivateKey(key, host), keyPEM}, {certmagic.StorageKeys.SiteMeta(key, host), meta},
		{certmagic.StorageKeys.SiteCert(key, host), chain}} {
		if err := store.Store(ctx, f.name, f.data); err != nil {
			c.log.Warn("acme: the certificate of the earlier version was not taken over", "host", host, "error", err)
			return
		}
	}
	c.log.Info("acme: certificate of the earlier version taken over", "host", host)
}

// record keeps the outcome of a certificate request for the status.
func (c *Certs) record(host string, leaf *x509.Certificate, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.status[host]
	if st == nil {
		return
	}
	now := c.now()
	if err != nil {
		st.failures++
		delay := firstRetry << (st.failures - 1)
		if delay > maxRetry || delay <= 0 {
			delay = maxRetry
		}
		st.next = now.Add(delay)
		next := st.next
		st.CertStatus = domain.CertStatus{State: "error", Error: shortError(err), NextTry: &next}
		if st.failures == 1 || st.failures%5 == 0 {
			c.log.Warn("acme: certificate", "host", host, "error", err, "retry", delay)
			c.notify(host, errors.New(st.Error))
		}
		return
	}
	first := st.State != "issued"
	st.failures, st.next = 0, now.Add(recheck)
	st.CertStatus = domain.CertStatus{State: "issued"}
	st.describe(leaf)
	if first {
		c.log.Info("acme: certificate ready", "host", host, "expires", st.NotAfter)
		c.notify(host, nil)
	}
}

func (st *hostState) describe(leaf *x509.Certificate) {
	if leaf == nil {
		return
	}
	nb, na := leaf.NotBefore, leaf.NotAfter
	st.NotBefore, st.NotAfter = &nb, &na
	st.Issuer = leaf.Issuer.CommonName
	if st.Issuer == "" && len(leaf.Issuer.Organization) > 0 {
		st.Issuer = leaf.Issuer.Organization[0]
	}
}

// Status returns the certificate status of an allowed host. A renewed
// certificate shows its new dates; one that could not be renewed in time is
// an error.
func (c *Certs) Status(host string) (domain.CertStatus, bool) {
	host = normHost(host)
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.status[host]
	if st == nil {
		return domain.CertStatus{}, false
	}
	if st.State == "issued" {
		if leaf := c.current(host); leaf != nil {
			st.describe(leaf)
		}
		if st.NotAfter != nil && !c.now().Before(*st.NotAfter) {
			out := st.CertStatus
			out.State, out.Error = "error", "the certificate expired"
			if st.renewing != "" {
				out.Error += ": " + st.renewing
			}
			return out, true
		}
	}
	return st.CertStatus, true
}

// HTTPHandler answers HTTP-01 challenges and passes every other request to
// fallback.
func (c *Certs) HTTPHandler(fallback http.Handler) http.Handler {
	return c.acme.HTTPChallengeHandler(fallback)
}

// Run requests certificates ahead of the first visitor until ctx ends.
// certmagic renews issued ones by itself with a third of their life left, or
// when the CA says so; requests that failed are repeated with a growing
// delay. The public listeners are open by then: they answer the CA.
func (c *Certs) Run(ctx context.Context) {
	defer c.cache.Stop()
	for {
		wait := c.pass(ctx)
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-c.wake:
		case <-t.C:
		}
		t.Stop()
	}
}

// pass requests what is due, a few at a time so that a name the CA cannot
// reach does not hold the others, and returns how long to sleep.
func (c *Certs) pass(ctx context.Context) time.Duration {
	c.mu.Lock()
	now := c.now()
	var due []string
	wait := recheck
	for h, st := range c.status {
		if !st.next.After(now) {
			due = append(due, h)
		} else if d := st.next.Sub(now); d < wait {
			wait = d
		}
	}
	c.mu.Unlock()
	sort.Strings(due)
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, h := range due {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			c.request(ctx, h)
		})
	}
	wg.Wait()
	if len(due) > 0 {
		return time.Second // look again at what this pass scheduled
	}
	return wait
}

func isChallenge(hello *tls.ClientHelloInfo) bool {
	return len(hello.SupportedProtos) == 1 && hello.SupportedProtos[0] == acmez.ACMETLS1Protocol
}

func normHost(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
}

func shortError(err error) string {
	var p acme.Problem
	if errors.As(err, &p) && p.Detail != "" {
		return p.Detail
	}
	s := err.Error()
	if len(s) > 300 {
		s = s[:300] + "..."
	}
	return s
}
