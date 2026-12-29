package app

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"capivaraflow/internal/dnscert"
)

// dnsCertSetting is the instance setting holding the name, the DNS service
// and the sealed token of HTTPS on a private network.
const dnsCertSetting = "https.dns"

type storedDNSCert struct {
	Provider string `json:"provider"`
	Domain   string `json:"domain"`
	IP       string `json:"ip,omitempty"`
	Token    string `json:"token"` // sealed by the vault, base64
}

// setupDNSCert builds the manager of the certificate proved through DNS and
// loads what an administrator saved. The token is kept sealed by the vault,
// in the same scope as the certificates.
func (a *App) setupDNSCert(ctx context.Context) *dnscert.Manager {
	m := &dnscert.Manager{
		Cache:     vaultCache{dir: autocert.DirCache(filepath.Join(a.Cfg.DataDir, "acme")), vault: a.Vault},
		Directory: a.Cfg.ACMEDirectory, Email: a.Cfg.ACMEEmail, Log: a.Log,
	}
	m.Persist = func(ctx context.Context, set *dnscert.Settings) error {
		if set == nil {
			return a.Store.SetSetting(ctx, dnsCertSetting, "")
		}
		sealed, err := a.Vault.Encrypt(ctx, acmeVaultScope, []byte(set.Token))
		if err != nil {
			return err
		}
		raw, err := json.Marshal(storedDNSCert{Provider: set.Provider, Domain: set.Domain, IP: set.IP,
			Token: base64.StdEncoding.EncodeToString(sealed)})
		if err != nil {
			return err
		}
		return a.Store.SetSetting(ctx, dnsCertSetting, string(raw))
	}
	m.URLs = a.dnsCertURLs
	m.OnChange = func() {
		a.privateListeners()
		if err := a.Routes.Reload(context.WithoutCancel(ctx)); err != nil {
			a.Log.Warn("domains: load", "error", err)
		}
	}
	var saved *dnscert.Settings
	if raw, err := a.Store.Setting(ctx, dnsCertSetting); err == nil && raw != "" {
		var st storedDNSCert
		if json.Unmarshal([]byte(raw), &st) == nil && st.Domain != "" {
			if sealed, err := base64.StdEncoding.DecodeString(st.Token); err == nil {
				if token, err := a.Vault.Decrypt(ctx, acmeVaultScope, sealed); err == nil {
					saved = &dnscert.Settings{Provider: st.Provider, Domain: st.Domain, IP: st.IP, Token: string(token)}
				} else {
					a.Log.Warn("https through DNS: the saved token cannot be read; set it again in Settings")
				}
			}
		}
	}
	m.Load(ctx, saved)
	return m
}

// dnsCertURLs lists where the network finds capivaraflow with the DNS
// certificate. When it finds it nowhere, closed says what is missing:
// dnscert.ClosedPorts or dnscert.ClosedAddress.
func (a *App) dnsCertURLs(domain string) (urls []string, closed string) {
	a.privMu.Lock()
	port, refused := a.privPort, errors.Is(a.privErr, fs.ErrPermission)
	a.privMu.Unlock()
	if host, p, err := net.SplitHostPort(a.Cfg.HTTPSAddr); port == "" && err == nil && !onlyHere(host) {
		port = p
	}
	if port == "443" {
		urls = append(urls, "https://"+domain)
	} else if port != "" {
		urls = append(urls, "https://"+net.JoinHostPort(domain, port))
	}
	if a.Cfg.TLSCertFile == "" && !onlyHere(a.Cfg.Address) {
		urls = append(urls, "https://"+net.JoinHostPort(domain, a.Cfg.Port))
	}
	switch installed := a.Cfg.UpdateRequestFile != ""; {
	case len(urls) > 0:
	case installed && refused:
		closed = dnscert.ClosedPorts
	default:
		closed = dnscert.ClosedAddress
	}
	return urls, closed
}

// The ports a browser asks when an address names none; tests use others.
var webHTTPS, webHTTP = ":443", ":80"

// privateListeners opens ports 443 and 80 for the DNS name when no public
// listener is configured, so the address needs no port. It is tried once
// HTTPS through DNS is on; a server that may not use those ports keeps
// answering on its own port.
func (a *App) privateListeners() {
	a.privMu.Lock()
	defer a.privMu.Unlock()
	if !a.privTried && a.DNSCert.Domain() != "" && a.Cfg.HTTPSAddr == "" {
		a.privTried = true
		if a.privHTTPS, a.privErr = listen(webHTTPS, a.Log); a.privErr != nil {
			a.Log.Info("https through DNS: port 443 is not available, the name answers only on capivaraflow's own port", "reason", listenError(webHTTPS, a.privErr))
			return
		}
		a.privPort = "443"
		a.Routes.SetHTTPS("443")
		if a.Cfg.HTTPAddr == "" {
			if a.privHTTP, _ = listen(webHTTP, a.Log); a.privHTTP != nil {
				a.Routes.SetHTTP("80")
			}
		}
	}
	if a.publicHandler == nil {
		return // served when there is one
	}
	if ln := a.privHTTPS; ln != nil {
		a.privServers = append(a.privServers, a.servePublic(ln, a.Routes.PublicHTTPS(a.publicHandler), a.Routes.PublicTLSConfig()))
	}
	if ln := a.privHTTP; ln != nil {
		a.privServers = append(a.privServers, a.servePublic(ln, a.Routes.PublicHTTP(a.publicHandler), nil))
	}
	a.privHTTPS, a.privHTTP = nil, nil
}

// httpsRedirect sends plain HTTP requests for the DNS name on capivaraflow's own
// port to HTTPS on the same port, once the certificate is there.
func (a *App) httpsRedirect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") == "" && a.DNSCert.Ready() {
			host := r.Host
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			if a.DNSCert.Covers(strings.ToLower(host)) {
				http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusPermanentRedirect)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// dualListener serves HTTP and HTTPS on one port: a connection that opens
// with a TLS handshake is wrapped in TLS, any other is served as it is. So
// capivaraflow's own port gains HTTPS the moment a certificate exists, without a
// restart and without breaking the plain address people already use.
type dualListener struct {
	net.Listener
	cfg    *tls.Config
	out    chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newDualListener(ln net.Listener, cfg *tls.Config) net.Listener {
	l := &dualListener{Listener: ln, cfg: cfg, out: make(chan net.Conn), closed: make(chan struct{})}
	go l.loop()
	return l
}

func (l *dualListener) loop() {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			select {
			case <-l.closed:
				return
			default:
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			time.Sleep(50 * time.Millisecond) // out of file descriptors and the like
			continue
		}
		go l.sniff(c)
	}
}

// sniff looks at the first byte: 0x16 starts a TLS handshake.
func (l *dualListener) sniff(c net.Conn) {
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	br := bufio.NewReaderSize(c, 16)
	first, err := br.Peek(1)
	if err != nil {
		_ = c.Close()
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	var conn net.Conn = &peekedConn{Conn: c, r: br}
	if first[0] == 0x16 {
		conn = tls.Server(conn, l.cfg)
	}
	select {
	case l.out <- conn:
	case <-l.closed:
		_ = c.Close()
	}
}

func (l *dualListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.out:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *dualListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return l.Listener.Close()
}

// peekedConn reads through the buffer that holds the sniffed byte.
type peekedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *peekedConn) Read(p []byte) (int, error) { return c.r.Read(p) }
