package dnscert

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"capivaraflow/internal/domain"
)

// Retry delays after a failed request. The CA allows only a few failed
// validations per name per hour, so failures back off.
const (
	firstRetry = 5 * time.Minute
	maxRetry   = 12 * time.Hour
	lookEvery  = 10 * time.Minute // the server's address is checked this often
)

// Settings is what the administrator chooses.
type Settings struct {
	Provider string `json:"provider"` // duckdns | desec
	Domain   string `json:"domain"`   // the full name, e.g. my-home.duckdns.org
	Token    string `json:"token,omitempty"`
	// IP is the address the name points at; empty follows the server's own
	// address on its network.
	IP string `json:"ip,omitempty"`
}

// Status is the state of the certificate for the API.
type Status struct {
	Enabled  bool   `json:"enabled"`
	Provider string `json:"provider,omitempty"`
	Domain   string `json:"domain,omitempty"`
	IP       string `json:"ip,omitempty"`     // the address the name points at
	AutoIP   bool   `json:"autoIp,omitempty"` // it follows the server's address
	// State: off | pending (being requested) | issued | error.
	State    string     `json:"state"`
	Error    string     `json:"error,omitempty"`
	NextTry  *time.Time `json:"nextTry,omitempty"`
	NotAfter *time.Time `json:"notAfter,omitempty"`
	Issuer   string     `json:"issuer,omitempty"`
	// Resolves tells whether this server's own DNS answers the name with the
	// address. False usually means the network's router drops public names
	// that point at private addresses.
	Resolves *bool `json:"resolves,omitempty"`
	// URLs are the addresses capivaraflow answers at with this certificate.
	// Without one, Closed says what the server lacks for the network to reach
	// it at the name (ClosedPorts or ClosedAddress).
	URLs   []string `json:"urls,omitempty"`
	Closed string   `json:"closed,omitempty"`
	// Detected is the server's own address on its network.
	Detected string `json:"detected,omitempty"`
}

// What a server lacks when nobody on the network can open its name.
const (
	// ClosedPorts: the service listens only inside its machine and may not
	// open port 443, which the installer's --public-ports allows.
	ClosedPorts = "ports"
	// ClosedAddress: it listens only inside its machine (the setting address).
	ClosedAddress = "address"
)

// Manager keeps one certificate from an ACME CA, proved through DNS, for
// the name the administrator chose and the names right under it.
type Manager struct {
	Cache      autocert.Cache // the account key and the certificate, sealed
	Directory  string         // ACME directory; empty uses Let's Encrypt
	Email      string
	Log        *slog.Logger
	HTTPClient *http.Client
	// Persist keeps the settings (nil: turned off) across restarts.
	Persist func(ctx context.Context, set *Settings) error
	// OnChange hears when the name or the certificate changed.
	OnChange func()
	// URLs lists the addresses capivaraflow answers at for the name, or what
	// it lacks to have one (see Status.Closed).
	URLs func(domain string) (urls []string, closed string)

	// Replaced in tests.
	provider   func(Settings) (Provider, error)
	propagated func(ctx context.Context, fqdn, value string) error
	localIP    func() (string, error)
	resolve    func(ctx context.Context, host string) ([]string, error)
	now        func() time.Time

	mu       sync.Mutex
	set      *Settings
	cert     *tls.Certificate
	pointed  string // the address last written at the DNS service
	failures int
	next     time.Time
	lastErr  string
	force    bool // Renew asked for a new certificate
	resolves *bool
	wake     chan struct{}
}

func (m *Manager) init() {
	if m.wake != nil {
		return
	}
	m.wake = make(chan struct{}, 1)
	if m.Log == nil {
		m.Log = slog.Default()
	}
	if m.Directory == "" {
		m.Directory = acme.LetsEncryptURL
	}
	if m.provider == nil {
		m.provider = func(s Settings) (Provider, error) { return NewProvider(s, m.HTTPClient) }
	}
	if m.propagated == nil {
		m.propagated = waitTXT
	}
	if m.localIP == nil {
		m.localIP = LocalIP
	}
	if m.resolve == nil {
		m.resolve = net.DefaultResolver.LookupHost
	}
	if m.now == nil {
		m.now = time.Now
	}
}

// LocalIP is the server's address on its network: the one it would use to
// reach the internet. Nothing is sent.
func LocalIP() (string, error) {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return "", errors.New("this server has no network address")
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String(), nil
}

// Load sets what was saved, at start. Nothing is requested until Run.
func (m *Manager) Load(ctx context.Context, set *Settings) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	m.set = set
	m.loadCert(ctx)
}

// loadCert reads the stored certificate of the current name. m.mu is held.
func (m *Manager) loadCert(ctx context.Context) {
	m.cert = nil
	if m.set == nil {
		return
	}
	if data, err := m.Cache.Get(ctx, certCacheKey(m.set.Domain)); err == nil {
		if c, err := parseBundle(data); err == nil && c.Leaf.VerifyHostname(m.set.Domain) == nil {
			m.cert = c
		}
	}
}

func validIP(s string) (string, error) {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil || ip.To4() == nil {
		return "", errors.New("the address is an IPv4 address, like 192.168.0.10")
	}
	return ip.To4().String(), nil
}

// Configure checks the settings against the DNS service (it points the name
// at the server), saves them and starts requesting the certificate. An
// empty token keeps the one already saved for the same service.
func (m *Manager) Configure(ctx context.Context, in Settings) error {
	m.mu.Lock()
	m.init()
	prev := m.set
	m.mu.Unlock()
	in.Provider = strings.ToLower(strings.TrimSpace(in.Provider))
	name, err := NormalizeDomain(in.Provider, in.Domain)
	if err != nil {
		return invalid(err.Error())
	}
	in.Domain = name
	in.Token = strings.TrimSpace(in.Token)
	if in.Token == "" && prev != nil && prev.Provider == in.Provider {
		in.Token = prev.Token
	}
	if in.Token == "" {
		return invalid("the token of your account at the DNS service is required")
	}
	if len(in.Token) > 500 {
		return invalid("the token is too long")
	}
	ip := strings.TrimSpace(in.IP)
	if ip != "" {
		if ip, err = validIP(ip); err != nil {
			return invalid(err.Error())
		}
		in.IP = ip
	} else if ip, err = m.localIP(); err != nil {
		return invalid(err.Error() + "; type the address the name should point at")
	}
	p, err := m.provider(in)
	if err != nil {
		return invalid(err.Error())
	}
	if err := p.SetAddress(ctx, ip); err != nil {
		return invalid(err.Error())
	}
	if m.Persist != nil {
		if err := m.Persist(ctx, &in); err != nil {
			return err
		}
	}
	m.mu.Lock()
	same := prev != nil && prev.Domain == in.Domain
	m.set, m.pointed = &in, ip
	m.failures, m.next, m.lastErr, m.resolves = 0, time.Time{}, "", nil
	if !same {
		m.loadCert(ctx)
	}
	m.mu.Unlock()
	m.changed()
	m.Wake()
	return nil
}

// Disable turns it off and forgets the token. The name's records stay at
// the DNS service; the certificate is deleted.
func (m *Manager) Disable(ctx context.Context) error {
	m.mu.Lock()
	m.init()
	prev := m.set
	m.mu.Unlock()
	if prev == nil {
		return nil
	}
	if m.Persist != nil {
		if err := m.Persist(ctx, nil); err != nil {
			return err
		}
	}
	_ = m.Cache.Delete(ctx, certCacheKey(prev.Domain))
	m.mu.Lock()
	m.set, m.cert, m.pointed, m.lastErr, m.failures, m.resolves = nil, nil, "", "", 0, nil
	m.next = time.Time{}
	m.mu.Unlock()
	m.changed()
	return nil
}

// Renew asks for a certificate now, whatever the wait after a failure.
func (m *Manager) Renew() error {
	m.mu.Lock()
	m.init()
	if m.set == nil {
		m.mu.Unlock()
		return invalid("HTTPS through DNS is off")
	}
	m.next, m.force = time.Time{}, true
	m.mu.Unlock()
	m.Wake()
	return nil
}

// Wake makes Run look now.
func (m *Manager) Wake() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) changed() {
	if m.OnChange != nil {
		m.OnChange()
	}
}

// Domain is the configured name, empty when off.
func (m *Manager) Domain() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.set == nil {
		return ""
	}
	return m.set.Domain
}

// Covers reports whether host is the name or a name right under it (what
// the wildcard certificate is valid for).
func (m *Manager) Covers(host string) bool {
	d := m.Domain()
	if d == "" || host == "" {
		return false
	}
	if host == d {
		return true
	}
	sub, ok := strings.CutSuffix(host, "."+d)
	return ok && sub != "" && !strings.Contains(sub, ".")
}

// Ready reports whether a certificate can be served.
func (m *Manager) Ready() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cert != nil && m.now().Before(m.cert.Leaf.NotAfter)
}

// GetCertificate serves the certificate to a handshake for a covered name.
func (m *Manager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	host := strings.TrimSuffix(strings.ToLower(hello.ServerName), ".")
	if !m.Covers(host) {
		return nil, fmt.Errorf("no certificate for %q", host)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cert == nil {
		return nil, fmt.Errorf("the certificate for %s is not ready yet", m.set.Domain)
	}
	return m.cert, nil
}

// Status describes the current state.
func (m *Manager) Status() Status {
	m.mu.Lock()
	m.init()
	st := Status{State: "off"}
	st.Detected, _ = m.localIP()
	if m.set == nil {
		m.mu.Unlock()
		return st
	}
	st.Enabled, st.Provider, st.Domain = true, m.set.Provider, m.set.Domain
	st.IP, st.AutoIP = m.set.IP, m.set.IP == ""
	if st.AutoIP {
		st.IP = m.pointed
	}
	st.Resolves = m.resolves
	st.State = "pending"
	if m.cert != nil {
		na := m.cert.Leaf.NotAfter
		st.State, st.NotAfter = "issued", &na
		st.Issuer = m.cert.Leaf.Issuer.CommonName
		if st.Issuer == "" && len(m.cert.Leaf.Issuer.Organization) > 0 {
			st.Issuer = m.cert.Leaf.Issuer.Organization[0]
		}
	}
	if m.lastErr != "" {
		st.Error = m.lastErr
		if m.cert == nil {
			st.State = "error"
		}
		if !m.next.IsZero() {
			next := m.next
			st.NextTry = &next
		}
	}
	domain := m.set.Domain
	m.mu.Unlock()
	if m.URLs != nil {
		st.URLs, st.Closed = m.URLs(domain)
	}
	return st
}

// Run keeps the name's address and the certificate current until ctx ends.
func (m *Manager) Run(ctx context.Context) {
	m.mu.Lock()
	m.init()
	m.mu.Unlock()
	for {
		wait := m.pass(ctx)
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-m.wake:
		case <-t.C:
		}
		t.Stop()
	}
}

// due tells whether the certificate should be requested: there is none, or
// less than a third of its life is left.
func due(cert *tls.Certificate, now time.Time) bool {
	if cert == nil {
		return true
	}
	life := cert.Leaf.NotAfter.Sub(cert.Leaf.NotBefore)
	return cert.Leaf.NotAfter.Sub(now) < life/3
}

// pass does what is due and returns how long to sleep.
func (m *Manager) pass(ctx context.Context) time.Duration {
	m.mu.Lock()
	if m.set == nil {
		m.mu.Unlock()
		return maxRetry
	}
	set, pointed, cert, next, force := *m.set, m.pointed, m.cert, m.next, m.force
	m.mu.Unlock()
	now := m.now()
	p, err := m.provider(set)
	if err != nil {
		m.fail(set.Domain, err)
		return lookEvery
	}
	// Keep the name on the server's address: it changes when the router
	// hands out another one.
	ip := set.IP
	if ip == "" {
		ip, _ = m.localIP()
	}
	if ip != "" && ip != pointed {
		if err := p.SetAddress(ctx, ip); err != nil {
			m.Log.Warn("dns certificate: address", "name", set.Domain, "error", err)
		} else {
			m.mu.Lock()
			if m.set != nil && m.set.Domain == set.Domain {
				m.pointed = ip
			}
			m.mu.Unlock()
			if pointed != "" {
				m.Log.Info("dns certificate: the name follows the server's new address", "name", set.Domain, "ip", ip)
			}
		}
	}
	m.checkResolves(ctx, set.Domain, ip)
	if !(due(cert, now) || force) || now.Before(next) {
		return lookEvery
	}
	ictx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	got, err := m.issue(ictx, set.Domain, p)
	cancel()
	if ctx.Err() != nil {
		return lookEvery
	}
	if err != nil {
		m.fail(set.Domain, err)
		return lookEvery
	}
	m.mu.Lock()
	if m.set == nil || m.set.Domain != set.Domain {
		m.mu.Unlock()
		return time.Second
	}
	m.cert, m.failures, m.lastErr, m.next, m.force = got, 0, "", time.Time{}, false
	m.mu.Unlock()
	m.Log.Info("dns certificate ready", "name", set.Domain, "expires", got.Leaf.NotAfter)
	m.changed()
	return lookEvery
}

func (m *Manager) fail(domain string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.set == nil || m.set.Domain != domain {
		return
	}
	m.failures++
	delay := firstRetry << (m.failures - 1)
	if delay > maxRetry || delay <= 0 {
		delay = maxRetry
	}
	m.next, m.lastErr = m.now().Add(delay), shortError(err)
	m.Log.Warn("dns certificate", "name", domain, "error", m.lastErr, "retry", delay)
}

// checkResolves asks this server's DNS for the name.
func (m *Manager) checkResolves(ctx context.Context, domain, ip string) {
	if ip == "" {
		return
	}
	qctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	addrs, _ := m.resolve(qctx, domain)
	ok := false
	for _, a := range addrs {
		ok = ok || a == ip
	}
	m.mu.Lock()
	if m.set != nil && m.set.Domain == domain {
		m.resolves = &ok
	}
	m.mu.Unlock()
}

func shortError(err error) string {
	var ae *acme.Error
	if errors.As(err, &ae) && ae.Detail != "" {
		return ae.Detail
	}
	var ze *acme.AuthorizationError
	if errors.As(err, &ze) && len(ze.Errors) > 0 {
		return ze.Errors[0].Error()
	}
	s := err.Error()
	if len(s) > 300 {
		s = s[:300] + "..."
	}
	return s
}

func invalid(msg string) error { return domain.Invalid("https", msg) }

// CertStatus is the certificate's state in the shape routes show.
func (m *Manager) CertStatus() domain.CertStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cert != nil {
		nb, na := m.cert.Leaf.NotBefore, m.cert.Leaf.NotAfter
		return domain.CertStatus{State: "issued", Issuer: m.cert.Leaf.Issuer.CommonName, NotBefore: &nb, NotAfter: &na}
	}
	if m.lastErr != "" {
		st := domain.CertStatus{State: "error", Error: m.lastErr}
		if !m.next.IsZero() {
			next := m.next
			st.NextTry = &next
		}
		return st
	}
	return domain.CertStatus{State: "pending"}
}
