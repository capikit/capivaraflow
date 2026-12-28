package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"sync"
	"time"

	"capivaraflow/internal/domain"
)

// panelHost is the panel's own domain now: the one that leads to it in the
// system workspace, or public_host. Empty without one.
func (a *App) panelHost() string { return a.Routes.PanelDomain() }

// publicURL is where people reach capivaraflow, for the links it writes
// (approval pages, the addresses that resume a run, what the assistant hands
// out): its own domain, else the name of Domain and HTTPS once that opens
// here, else the address an administrator opens the panel at, else the one in
// the settings. It is asked for each link, so a change in the panel is
// followed at once.
func (a *App) publicURL() string {
	if host := a.panelHost(); host != "" {
		return "https://" + host
	}
	if a.DNSCert != nil && a.DNSCert.Ready() {
		if urls, _ := a.dnsCertURLs(a.DNSCert.Domain()); len(urls) > 0 {
			return urls[0]
		}
	}
	if at := a.reached.url(); at != "" {
		return at
	}
	host, scheme := a.Cfg.Address, "http://"
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	if a.Cfg.TLSCertFile != "" {
		scheme = "https://"
	}
	return scheme + net.JoinHostPort(host, a.Cfg.Port)
}

// onlyHere reports whether an address listened on is open to this machine
// alone.
func onlyHere(host string) bool {
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || (err == nil && ip.IsLoopback())
}

// reachedSetting keeps the address an administrator opens the panel at.
const reachedSetting = "server.reached_at"

// reachedAt is the address (scheme and host) an administrator opens the panel
// at. The links of a server without a domain begin with it: what the server
// listens on, such as 0.0.0.0, leads other people nowhere.
type reachedAt struct {
	st interface {
		Setting(ctx context.Context, key string) (string, error)
		SetSetting(ctx context.Context, key, value string) error
	}
	log *slog.Logger
	// apps reports whether only applications answer at a host: the panel's
	// links would lead nowhere there.
	apps func(host string) bool

	mu   sync.Mutex
	read bool
	base string
	used time.Time // when an administrator last came through base
}

// url is the address, without a slash at the end ("": none known).
func (o *reachedAt) url() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.kept()
}

// kept reads the address of the last time the server ran, once. Called with
// o.mu held.
func (o *reachedAt) kept() string {
	if !o.read {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		at, err := o.st.Setting(ctx, reachedSetting)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return "" // asked again for the next link
		}
		o.read, o.base = true, at
	}
	return o.base
}

// note takes the address an administrator uses. One that only works on the
// machine itself says nothing to the others, and one of two in use at the same
// time stays.
func (o *reachedAt) note(base string) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || onlyHere(u.Hostname()) || o.apps(u.Host) {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if now := o.kept(); now == base {
		o.used = time.Now()
		return
	} else if now != "" && time.Since(o.used) < 10*time.Minute {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := o.st.SetSetting(ctx, reachedSetting, base); err != nil {
		o.log.Warn("the server's address was not kept", "err", err)
		return
	}
	o.read, o.base, o.used = true, base, time.Now()
}
