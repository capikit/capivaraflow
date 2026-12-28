package app

import (
	"context"
	"log/slog"
	"net"
	"net/url"
	"sync"
	"time"

	"capivaraflow/internal/config"
	"capivaraflow/internal/infra/gateway"
	"capivaraflow/internal/store"
)

// reachedSetting keeps the address an administrator opens the panel at.
const reachedSetting = "server.reached_at"

// ownAddress answers where people reach this server, for the links it writes
// in messages (approvals, forms, webhooks). An administrator may change that
// at any time, so it is worked out again every few seconds.
type ownAddress struct {
	cfg *config.Config
	st  *store.Store
	log *slog.Logger
	// https is the first address of the name chosen in Domain and HTTPS, once
	// its certificate is there ("" before).
	https func() string

	// apps reports whether only applications answer at a host: the panel's
	// links would lead nowhere there.
	apps func(host string) bool

	mu      sync.Mutex
	known   string
	until   time.Time
	reached string
	used    time.Time // when an administrator last came through reached
}

func (o *ownAddress) serveHTTPS(first func() string) {
	o.mu.Lock()
	o.https, o.until = first, time.Time{}
	o.mu.Unlock()
}

// url is the address, without a slash at the end.
func (o *ownAddress) url() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.known == "" || time.Now().After(o.until) {
		o.known, o.until = o.find(), time.Now().Add(5*time.Second)
	}
	return o.known
}

// find looks in the order people would say: the panel's domain, the name of
// Domain and HTTPS, the address an administrator opens the panel at, and the
// one of the machine itself.
func (o *ownAddress) find() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if host, err := gateway.New(o.st, gateway.Config{Store: o.st}).PanelDomain(ctx); err == nil && host != "" {
		return "https://" + host
	}
	if o.cfg.PublicHost != "" {
		return "https://" + o.cfg.PublicHost
	}
	if o.https != nil {
		if at := o.https(); at != "" {
			return at
		}
	}
	if at, err := o.st.Setting(ctx, reachedSetting); err == nil && at != "" {
		return at
	}
	host := o.cfg.Address
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, o.cfg.Port)
}

// reachedAt notes the address (scheme and host) an administrator uses. One
// that only works on the machine itself says nothing about the others, and
// one of two in use at the same time stays.
func (o *ownAddress) reachedAt(base string) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.Hostname() == "localhost" || o.apps != nil && o.apps(u.Host) {
		return
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && ip.IsLoopback() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.reached == base {
		o.used = time.Now()
		return
	}
	if o.reached != "" && time.Since(o.used) < 10*time.Minute {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := o.st.SetSetting(ctx, reachedSetting, base); err != nil {
		o.log.Warn("the server's address was not kept", "error", err)
		return
	}
	o.reached, o.used, o.until = base, time.Now(), time.Time{}
}
