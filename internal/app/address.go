package app

import (
	"net"
	"net/netip"
)

// panelHost is the panel's own domain now: the one that leads to it in the
// system workspace, or public_host. Empty without one.
func (a *App) panelHost() string { return a.Routes.PanelDomain() }

// publicURL is where people reach capivaraflow, for the links it writes
// (approval pages, the addresses that resume a run, what the assistant hands
// out): its own domain, else the name of Domain and HTTPS once that opens
// here, else the address in the settings. It is asked for each link, so a
// change in the panel is followed at once.
func (a *App) publicURL() string {
	if host := a.panelHost(); host != "" {
		return "https://" + host
	}
	if a.DNSCert != nil && a.DNSCert.Ready() {
		if urls, _ := a.dnsCertURLs(a.DNSCert.Domain()); len(urls) > 0 {
			return urls[0]
		}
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
