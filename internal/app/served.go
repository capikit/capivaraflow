package app

import (
	"net"
	"net/netip"
	"strconv"

	"capivaraflow/internal/config"
	"capivaraflow/internal/netguard"
	"capivaraflow/internal/routing"
)

// servedPorts are the ports of this server open to anyone who can reach it:
// capivaraflow's own, the routes' public listeners and the tcp routes'.
// Workflows and containers may call them at the server's own address, and
// nothing else there.
func servedPorts(cfg *config.Config) []netguard.Ports {
	var out []netguard.Ports
	add := func(host, port string) {
		if ip, err := netip.ParseAddr(host); host == "localhost" || (err == nil && ip.IsLoopback()) {
			return // only this machine reaches it
		}
		if n, err := strconv.ParseUint(port, 10, 16); err == nil && n > 0 {
			out = append(out, netguard.Ports{From: uint16(n), To: uint16(n)})
		}
	}
	add(cfg.Address, cfg.Port)
	for _, addr := range []string{cfg.HTTPAddr, cfg.HTTPSAddr} {
		if host, port, err := net.SplitHostPort(addr); err == nil {
			add(host, port)
		}
	}
	if t, err := routing.ParseTCPPorts(cfg.TCPPorts); err == nil && t.Min > 0 {
		out = append(out, netguard.Ports{From: uint16(t.Min), To: uint16(t.Max)})
	}
	return out
}
