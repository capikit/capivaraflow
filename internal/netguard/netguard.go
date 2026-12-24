// Package netguard is the one way out to the network for connections that a
// workspace user, a workflow or the assistant can point at an address: HTTP
// steps, feeds, providers' base URLs, mail, SSH, databases, Docker hosts and
// so on. It refuses addresses of the server itself and of its private
// surroundings, so a workflow cannot use capivaraflow to reach what only the
// server can reach (its own API on loopback, the cloud's metadata service,
// other services on the LAN).
//
// The check runs on the resolved address at connect time (net.Dialer.Control),
// so a name that resolves to a refused address, a name whose DNS answer
// changes between two lookups and every redirect hop are all covered.
//
// Always refused: loopback, unspecified, link-local (169.254.0.0/16 with the
// cloud metadata address, fe80::/10), multicast and broadcast, also in their
// IPv4-mapped IPv6 forms. Refused unless outbound.allow_private is on:
// private ranges (10/8, 172.16/12, 192.168/16, fc00::/7, 100.64/10).
// The server's own public addresses are refused too, except on the ports it
// serves to everyone (its own, the routes'): Config.Served.
// Containers on private networks follow the same policy (CheckContainer).
// Addresses in outbound.allow (CIDR ranges, single addresses or host names)
// are always allowed, whatever the range: that is how an administrator opens
// a model server on localhost or a Jenkins on the LAN.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Config is what the server configuration says (outbound.*).
type Config struct {
	// AllowPrivate opens the private ranges (outbound.allow_private).
	AllowPrivate bool
	// Allow lists CIDR ranges, addresses or host names that are always
	// allowed (outbound.allow).
	Allow []string
	// Lookup resolves host names; nil uses the system resolver. Tests set it
	// to make a name resolve to a chosen address.
	Lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	// Served are the ports of this server that anyone may reach: the
	// panel's and the routes'. The rest of its addresses stays closed.
	Served []Ports
	// Own lists this server's addresses; nil asks the system. Tests set it.
	Own func() []netip.Addr
}

// Ports is a range of ports, both ends included.
type Ports struct{ From, To uint16 }

// policy is a parsed Config.
type policy struct {
	allowPrivate bool
	prefixes     []netip.Prefix
	hosts        map[string]bool
	lookup       func(ctx context.Context, host string) ([]netip.Addr, error)
	served       []Ports
	own          func() []netip.Addr

	mu    sync.Mutex
	cache map[string]hostAddrs // resolved addresses of the allowed host names
}

type hostAddrs struct {
	addrs []netip.Addr
	at    time.Time
}

var current atomic.Pointer[policy]

func init() { current.Store(mustParse(Config{})) }

// Configure installs the policy every guarded dialer and client uses from
// now on. It fails on an entry of Allow that is neither a CIDR range, an
// address nor a host name, so a typo does not silently open nothing.
func Configure(c Config) error {
	p, err := parse(c)
	if err != nil {
		return err
	}
	current.Store(p)
	return nil
}

// Validate checks the entries of outbound.allow without installing them.
func Validate(allow []string) error {
	_, err := parse(Config{Allow: allow})
	return err
}

// Swap installs c and returns a function that restores the previous policy.
// It is meant for tests, whose httptest servers listen on loopback.
func Swap(c Config) (restore func()) {
	old := current.Load()
	current.Store(mustParse(c))
	return func() { current.Store(old) }
}

// AllowLoopbackForTests opens loopback for the rest of the process (and
// nothing else). Only tests call it, from TestMain, so their httptest servers
// can be reached through the guarded clients.
func AllowLoopbackForTests() {
	current.Store(mustParse(Config{Allow: []string{"127.0.0.0/8", "::1/128"}}))
}

func mustParse(c Config) *policy {
	p, err := parse(c)
	if err != nil {
		panic(err)
	}
	return p
}

func parse(c Config) (*policy, error) {
	p := &policy{allowPrivate: c.AllowPrivate, hosts: map[string]bool{}, lookup: c.Lookup, cache: map[string]hostAddrs{},
		served: c.Served, own: c.Own}
	if p.own == nil {
		p.own = systemAddrs
	}
	for _, v := range c.Allow {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if pf, err := netip.ParsePrefix(v); err == nil {
			p.prefixes = append(p.prefixes, pf.Masked())
			continue
		}
		if a, err := netip.ParseAddr(strings.Trim(v, "[]")); err == nil {
			a = a.Unmap()
			p.prefixes = append(p.prefixes, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		h := normHost(v)
		if !validHost(h) {
			return nil, fmt.Errorf("outbound.allow: %q is not a CIDR range, an address or a host name", v)
		}
		p.hosts[h] = true
	}
	return p, nil
}

func normHost(h string) string { return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".") }

func validHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	return true
}

// BlockedError is the refusal of an address. Its message names the setting
// that would open it.
type BlockedError struct {
	Host string // the name asked for, when there was one
	Addr netip.Addr
	Kind string // loopback, private, link-local...
}

func (e *BlockedError) Error() string {
	what := e.Addr.String()
	if e.Host != "" && e.Host != what {
		what = fmt.Sprintf("%s (%s)", e.Host, e.Addr)
	}
	hint := "add it to outbound.allow in the server configuration to allow it"
	if e.Kind == "private" {
		hint = "set outbound.allow_private: true or add it to outbound.allow in the server configuration to allow it"
	}
	return fmt.Sprintf("outbound connection to %s is blocked: %s addresses are refused (%s)", what, e.Kind, hint)
}

// IsBlocked reports whether err is (or wraps) a refusal by this package.
func IsBlocked(err error) bool {
	var b *BlockedError
	return errors.As(err, &b)
}

var (
	cgnat     = netip.MustParsePrefix("100.64.0.0/10")
	thisNet   = netip.MustParsePrefix("0.0.0.0/8")
	broadcast = netip.MustParseAddr("255.255.255.255")
)

// kind classifies an address: "" when it is public.
func kind(a netip.Addr) (k string, always bool) {
	a = a.Unmap()
	switch {
	case !a.IsValid():
		return "invalid", true
	case a.IsLoopback():
		return "loopback", true
	case a.IsUnspecified() || (a.Is4() && thisNet.Contains(a)):
		return "unspecified", true
	case a.IsLinkLocalUnicast():
		return "link-local", true
	case a.IsMulticast() || a.IsLinkLocalMulticast() || a.IsInterfaceLocalMulticast() || a == broadcast:
		return "multicast", true
	case a.IsPrivate() || cgnat.Contains(a):
		return "private", false
	}
	return "", false
}

// Check reports whether the current policy lets a connection go to addr
// (address and port). host is the name that was asked for, used in the message and matched
// against the host names of outbound.allow.
func Check(ctx context.Context, host string, addr netip.AddrPort) error {
	return current.Load().check(ctx, host, addr)
}

// CheckContainer is Check for a connection a container makes from its private
// network. Its own routes stay within reach by their public names, also where
// those lead to a private address of this server.
func CheckContainer(ctx context.Context, network string, addr netip.AddrPort) error {
	p := current.Load()
	if network == "tcp" && p.isServed(addr.Port()) && p.isOwn(addr.Addr().Unmap()) {
		return nil
	}
	return p.check(ctx, "", addr)
}

func (p *policy) isServed(port uint16) bool {
	for _, r := range p.served {
		if port >= r.From && port <= r.To {
			return true
		}
	}
	return false
}

func (p *policy) isOwn(addr netip.Addr) bool { return slices.Contains(p.own(), addr) }

// ownFor is how long the server's addresses are remembered.
const ownFor = 10 * time.Second

var ownCache struct {
	sync.Mutex
	addrs []netip.Addr
	at    time.Time
}

// systemAddrs are the addresses of this machine's interfaces.
func systemAddrs() []netip.Addr {
	ownCache.Lock()
	defer ownCache.Unlock()
	if time.Since(ownCache.at) < ownFor {
		return ownCache.addrs
	}
	list, err := net.InterfaceAddrs()
	if err != nil {
		return ownCache.addrs // the last known ones
	}
	addrs := make([]netip.Addr, 0, len(list))
	for _, a := range list {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok {
				addrs = append(addrs, ip.Unmap())
			}
		}
	}
	ownCache.addrs, ownCache.at = addrs, time.Now()
	return addrs
}

func (p *policy) check(ctx context.Context, host string, ap netip.AddrPort) error {
	addr := ap.Addr().Unmap()
	k, always := kind(addr)
	if k == "" && !p.isServed(ap.Port()) && p.isOwn(addr) {
		k, always = "this server's own", true
	}
	if k == "" {
		return nil
	}
	if k != "invalid" && p.allowed(ctx, host, addr) {
		return nil
	}
	if !always && k == "private" && p.allowPrivate {
		return nil
	}
	return &BlockedError{Host: host, Addr: addr, Kind: k}
}

func (p *policy) allowed(ctx context.Context, host string, addr netip.Addr) bool {
	for _, pf := range p.prefixes {
		if pf.Contains(addr) {
			return true
		}
	}
	if len(p.hosts) == 0 {
		return false
	}
	if host != "" && p.hosts[normHost(host)] {
		return true
	}
	// The connection may have been made to an address (a redirect, or a
	// client that resolves names itself): allow it when an allowed host name
	// resolves to it.
	for h := range p.hosts {
		for _, a := range p.hostAddrs(ctx, h) {
			if a == addr {
				return true
			}
		}
	}
	return false
}

func (p *policy) hostAddrs(ctx context.Context, h string) []netip.Addr {
	p.mu.Lock()
	c, ok := p.cache[h]
	p.mu.Unlock()
	if ok && time.Since(c.at) < 30*time.Second {
		return c.addrs
	}
	addrs, _ := p.resolve(ctx, h)
	p.mu.Lock()
	p.cache[h] = hostAddrs{addrs: addrs, at: time.Now()}
	p.mu.Unlock()
	return addrs
}

func (p *policy) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if p.lookup != nil {
		return p.lookup(ctx, host)
	}
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// control is the net.Dialer.Control hook: it sees the address the socket is
// about to connect to, after every name has been resolved.
func control(ctx context.Context, host string) func(network, address string, _ syscall.RawConn) error {
	return func(network, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return fmt.Errorf("outbound connection to %s is blocked: not an address", address)
		}
		return Check(ctx, host, ap)
	}
}

// Dialer returns a net.Dialer whose connections pass the policy. It suits
// libraries that take a *net.Dialer; DialContext is better where a dial
// function fits, because it also matches allowed host names before resolving.
func Dialer(timeout time.Duration) *net.Dialer {
	return &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second, Control: control(context.Background(), "")}
}

// DialContext connects to addr (host:port) when the policy allows every
// address it reaches. It resolves the name itself, refuses before dialling
// when every answer is refused, and checks again on the socket.
func DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return dial(ctx, 30*time.Second, network, addr)
}

// DialTimeout is DialContext with a connect timeout.
func DialTimeout(timeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		return dial(ctx, timeout, network, addr)
	}
}

func dial(ctx context.Context, timeout time.Duration, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	p := current.Load()
	var ips []netip.Addr
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		ips = []netip.Addr{a}
	} else {
		if ips, err = p.resolve(ctx, host); err != nil {
			return nil, err
		}
	}
	pn, _ := net.DefaultResolver.LookupPort(ctx, network, port) // a wrong one fails when dialling
	var firstErr error
	for _, ip := range ips {
		if (network == "tcp4" || network == "udp4") && !ip.Unmap().Is4() || (network == "tcp6" || network == "udp6") && ip.Unmap().Is4() {
			continue
		}
		if err := p.check(ctx, host, netip.AddrPortFrom(ip, uint16(pn))); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		d := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second, Control: control(ctx, host)}
		c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return c, nil
		}
		if firstErr == nil || IsBlocked(firstErr) {
			firstErr = err
		}
	}
	if firstErr == nil {
		firstErr = fmt.Errorf("no address found for %s", host)
	}
	return nil, firstErr
}

// Transport returns an http.Transport whose every connection, redirects
// included, passes the policy. It uses no proxy from the environment: a
// proxy would make the connection on capivaraflow's behalf, past the check.
func Transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = DialContext
	return t
}

// Client returns an http.Client on Transport with the given timeout (0: none).
func Client(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: Transport()}
}
