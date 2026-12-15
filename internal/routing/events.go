package routing

import (
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
)

// OnResult sets what hears of a certificate issued for the first time and
// of failed requests (the first, then every fifth, like the log). It runs
// in its own goroutine, outside the certificate manager's lock.
func (c *Certs) OnResult(fn func(host string, err error)) {
	c.mu.Lock()
	c.onResult = fn
	c.mu.Unlock()
}

// notify passes a result on. Called with c.mu held.
func (c *Certs) notify(host string, err error) {
	if fn := c.onResult; fn != nil {
		go fn(host, err)
	}
}

// UseEvents makes the router record certificate events on the routes of
// each host. Call it before SetTLS.
func (r *Router) UseEvents(rec *events.Recorder) {
	r.mu.Lock()
	r.events = rec
	r.mu.Unlock()
}

// certResult records a certificate result on every route of the host
// with automatic HTTPS.
func (r *Router) certResult(host string, err error) {
	r.mu.RLock()
	rec := r.events
	var list []domain.Route
	for _, rt := range r.routes {
		if rt.Host == host && rt.TLSMode() == domain.TLSAuto {
			list = append(list, rt)
		}
	}
	r.mu.RUnlock()
	for _, rt := range list {
		if err != nil {
			rec.Warning(events.ForRoute(rt), domain.ReasonCertFailed, "Certificate for %s failed: %v", host, err)
		} else {
			rec.Normal(events.ForRoute(rt), domain.ReasonCertIssued, "Certificate issued for %s", host)
		}
	}
}
