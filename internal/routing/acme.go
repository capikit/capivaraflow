package routing

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme"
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
	Email     string         // contact for the CA account, optional
	Directory string         // ACME directory URL; empty uses Let's Encrypt
	Cache     autocert.Cache // where the account key and certificates are kept
	Log       *slog.Logger
	// HTTPClient talks to the CA; nil uses http.DefaultClient (tests use a fake CA).
	HTTPClient *http.Client
}

// Certs obtains and renews certificates from an ACME CA for exactly the
// hosts it is given (the routes with tls auto and capivaraflow's public host). A
// TLS handshake for any other name is refused before the CA is contacted, so
// nobody can make capivaraflow request certificates for arbitrary names.
type Certs struct {
	m   *autocert.Manager
	log *slog.Logger
	now func() time.Time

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
}

// NewCerts builds the certificate manager. Nothing is requested until Run
// starts or a handshake arrives for an allowed host.
func NewCerts(cfg ACMEConfig) *Certs {
	dir := cfg.Directory
	if dir == "" {
		dir = LetsEncrypt
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	c := &Certs{log: log, now: time.Now, hosts: map[string]bool{}, status: map[string]*hostState{}, wake: make(chan struct{}, 1)}
	client := &acme.Client{DirectoryURL: dir, UserAgent: "capivaraflow"}
	if cfg.HTTPClient != nil {
		client.HTTPClient = cfg.HTTPClient
	}
	c.m = &autocert.Manager{
		// Turning automatic HTTPS on is the administrator accepting the CA's
		// subscriber agreement; docs/security.md says so.
		Prompt:     autocert.AcceptTOS,
		Cache:      cfg.Cache,
		HostPolicy: c.policy,
		Email:      cfg.Email,
		Client:     client,
	}
	return c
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
	for h := range c.status {
		if !next[h] {
			delete(c.status, h)
		}
	}
	c.hosts = next
	c.mu.Unlock()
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

// policy is autocert's HostPolicy: only the configured hosts.
func (c *Certs) policy(_ context.Context, host string) error {
	if !c.Allowed(host) {
		return fmt.Errorf("no route with automatic HTTPS for %q", normHost(host))
	}
	return nil
}

// GetCertificate serves the certificate for an allowed host, requesting it
// when needed. TLS-ALPN-01 challenge handshakes from the CA go straight to
// autocert, which answers only for domains it is validating.
func (c *Certs) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	if isChallenge(hello) {
		return c.m.GetCertificate(hello)
	}
	host := normHost(hello.ServerName)
	c.mu.Lock()
	st := c.status[host]
	if st == nil || !c.hosts[host] {
		c.mu.Unlock()
		return nil, fmt.Errorf("no route with automatic HTTPS for %q", host)
	}
	if st.State == "error" && c.now().Before(st.next) {
		err := fmt.Errorf("certificate for %s failed (%s); next try at %s", host, st.Error, st.next.Format(time.RFC3339))
		c.mu.Unlock()
		return nil, err
	}
	c.mu.Unlock()
	cert, err := c.m.GetCertificate(hello)
	c.record(host, cert, err)
	return cert, err
}

// record keeps the outcome of a certificate request for the status.
func (c *Certs) record(host string, cert *tls.Certificate, err error) {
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
	if cert != nil && cert.Leaf != nil {
		nb, na := cert.Leaf.NotBefore, cert.Leaf.NotAfter
		st.NotBefore, st.NotAfter = &nb, &na
		st.Issuer = cert.Leaf.Issuer.CommonName
		if st.Issuer == "" && len(cert.Leaf.Issuer.Organization) > 0 {
			st.Issuer = cert.Leaf.Issuer.Organization[0]
		}
	}
	if first {
		c.log.Info("acme: certificate ready", "host", host, "expires", st.NotAfter)
		c.notify(host, nil)
	}
}

// Status returns the certificate status of an allowed host.
func (c *Certs) Status(host string) (domain.CertStatus, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.status[normHost(host)]
	if st == nil {
		return domain.CertStatus{}, false
	}
	return st.CertStatus, true
}

// HTTPHandler answers HTTP-01 challenges and passes every other request to
// fallback.
func (c *Certs) HTTPHandler(fallback http.Handler) http.Handler {
	return c.m.HTTPHandler(fallback)
}

// Run requests certificates ahead of the first visitor and keeps the status
// current until ctx ends. autocert renews issued certificates by itself 30
// days before they expire; failures are retried with a growing delay.
func (c *Certs) Run(ctx context.Context) {
	for {
		wait := c.pass()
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

// pass requests what is due and returns how long to sleep.
func (c *Certs) pass() time.Duration {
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
	for _, h := range due {
		// A client hello that announces ECDSA support gets the smaller ECDSA
		// certificate, the one browsers use.
		_, _ = c.GetCertificate(&tls.ClientHelloInfo{ServerName: h,
			CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}})
	}
	if len(due) > 0 {
		return time.Second // look again at what this pass scheduled
	}
	return wait
}

func isChallenge(hello *tls.ClientHelloInfo) bool {
	return len(hello.SupportedProtos) == 1 && hello.SupportedProtos[0] == acme.ALPNProto
}

func normHost(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
}

func shortError(err error) string {
	var ae *acme.Error
	if errors.As(err, &ae) && ae.Detail != "" {
		return ae.Detail
	}
	s := err.Error()
	if len(s) > 300 {
		s = s[:300] + "..."
	}
	return s
}
