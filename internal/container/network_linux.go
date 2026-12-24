package container

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"capivaraflow/internal/netguard"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/link/fdbased"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"
)

// Private networks, rootless. Each container on a named network has a TUN
// device, eth0, in its own network namespace; init hands its descriptor to
// the engine, which runs a user-space TCP/IP stack (gVisor's netstack) per
// network. That stack is the network's router:
//
//   - between containers of the network, by address or by name;
//   - DNS on the gateway address: container names and aliases, anything
//     else asked of the server's own resolvers;
//   - to the internet through ordinary sockets of the capivaraflow process, so
//     no root, bridge, veth or iptables is needed (like slirp4netns or
//     pasta, but inside the binary).
//
// TCP connections are terminated and opened again by the stack, so a
// container sees TCP peers on its network as the gateway address. UDP between
// containers keeps the sender's address: the stack relays each flow through
// a pair of endpoints, one facing the sender as the receiver's address and
// one facing the receiver as the sender's address (the NICs spoof).

const (
	netMTU      = 1500
	netBase     = "10.89.0.0/16"   // one /24 per network
	udpIdle     = 60 * time.Second // a UDP flow with no datagram either way expires
	maxUDPFlows = 512              // concurrent UDP flows per network (each holds two 64 KiB buffers)
	dnsTimeout  = 4 * time.Second
	dialTimeout = 10 * time.Second
)

// netAddrs is what init needs to configure eth0.
type netAddrs struct {
	Address string `json:"address"` // 10.89.3.7/24
	Gateway string `json:"gateway"` // 10.89.3.1, also the DNS server
	MTU     int    `json:"mtu"`
}

type networks struct {
	file string
	log  *slog.Logger

	mu     sync.Mutex
	saved  map[string]string // name -> prefix, kept across restarts
	active map[string]*vnet
}

type vnet struct {
	name   string
	prefix netip.Prefix
	gw     netip.Addr
	st     *stack.Stack
	log    *slog.Logger

	udpFlows atomic.Int32 // relayed UDP flows open now

	mu      sync.Mutex
	nextNIC tcpip.NICID
	members map[string]*member // by container id
}

type member struct {
	fd    int
	nic   tcpip.NICID
	ip    netip.Addr
	names []string
}

func newNetworks(root string, log *slog.Logger) *networks {
	nw := &networks{file: filepath.Join(root, "networks.json"), log: log, saved: map[string]string{}, active: map[string]*vnet{}}
	if raw, err := os.ReadFile(nw.file); err == nil {
		_ = json.Unmarshal(raw, &nw.saved)
	}
	return nw
}

// isNamed reports whether a container network mode is a named network.
func isNamed(network string) bool {
	return network != "" && network != NetworkNone && network != NetworkHost
}

// prefixOf returns the network's subnet, allocating one the first time.
func (nw *networks) prefixOf(name string) (netip.Prefix, error) {
	nw.mu.Lock()
	defer nw.mu.Unlock()
	if p, ok := nw.saved[name]; ok {
		return netip.ParsePrefix(p)
	}
	used := map[string]bool{}
	for _, p := range nw.saved {
		used[p] = true
	}
	base := netip.MustParsePrefix(netBase).Addr().As4()
	for i := 1; i < 255; i++ {
		p := netip.PrefixFrom(netip.AddrFrom4([4]byte{base[0], base[1], byte(i), 0}), 24)
		if !used[p.String()] {
			nw.saved[name] = p.String()
			raw, _ := json.MarshalIndent(nw.saved, "", "  ")
			if err := os.WriteFile(nw.file, raw, 0o600); err != nil {
				return netip.Prefix{}, err
			}
			return p, nil
		}
	}
	return netip.Prefix{}, errors.New("no free subnet: at most 254 networks")
}

// allocate picks a free address on the network; taken are the addresses
// containers of the network already hold.
func (nw *networks) allocate(name string, taken map[netip.Addr]bool) (netAddrs, error) {
	p, err := nw.prefixOf(name)
	if err != nil {
		return netAddrs{}, err
	}
	a := p.Addr().As4()
	gw := netip.AddrFrom4([4]byte{a[0], a[1], a[2], 1})
	for i := 2; i < 255; i++ {
		ip := netip.AddrFrom4([4]byte{a[0], a[1], a[2], byte(i)})
		if !taken[ip] {
			return netAddrs{Address: netip.PrefixFrom(ip, p.Bits()).String(), Gateway: gw.String(), MTU: netMTU}, nil
		}
	}
	return netAddrs{}, fmt.Errorf("network %s is full", name)
}

// get returns the running stack of a network, starting it if needed.
func (nw *networks) get(name string) (*vnet, error) {
	p, err := nw.prefixOf(name)
	if err != nil {
		return nil, err
	}
	nw.mu.Lock()
	defer nw.mu.Unlock()
	if v := nw.active[name]; v != nil {
		return v, nil
	}
	a := p.Addr().As4()
	v := &vnet{name: name, prefix: p, gw: netip.AddrFrom4([4]byte{a[0], a[1], a[2], 1}), log: nw.log, nextNIC: 1, members: map[string]*member{}}
	v.st = stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol, icmp.NewProtocol4},
	})
	tf := tcp.NewForwarder(v.st, 0, 1024, v.handleTCP)
	v.st.SetTransportProtocolHandler(tcp.ProtocolNumber, tf.HandlePacket)
	uf := udp.NewForwarder(v.st, v.handleUDP)
	v.st.SetTransportProtocolHandler(udp.ProtocolNumber, uf.HandlePacket)
	nw.active[name] = v
	return v, nil
}

// attach connects a container's eth0 (the TUN descriptor init sent) to the
// network. The returned closer detaches it.
func (v *vnet) attach(id string, fd int, ip netip.Addr, names []string) (func(), error) {
	ep, err := fdbased.New(&fdbased.Options{FDs: []int{fd}, MTU: netMTU})
	if err != nil {
		return nil, fmt.Errorf("network %s: %w", v.name, err)
	}
	v.mu.Lock()
	if old := v.members[id]; old != nil {
		v.mu.Unlock()
		v.detach(id)
		v.mu.Lock()
	}
	nic := v.nextNIC
	v.nextNIC++
	v.mu.Unlock()
	if terr := v.st.CreateNIC(nic, ep); terr != nil {
		return nil, fmt.Errorf("network %s: %s", v.name, terr)
	}
	ok := false
	defer func() {
		if !ok {
			_ = v.st.RemoveNIC(nic)
		}
	}()
	_ = v.st.SetPromiscuousMode(nic, true)
	_ = v.st.SetSpoofing(nic, true)
	// The gateway address on every port of the switch: the stack answers
	// from it when it connects to a container.
	_ = v.st.AddProtocolAddress(nic, tcpip.ProtocolAddress{Protocol: ipv4.ProtocolNumber, AddressWithPrefix: netip.PrefixFrom(v.gw, 32)}, stack.AddressProperties{})
	v.st.AddRoute(tcpip.Route{Destination: netip.PrefixFrom(ip, 32), NIC: nic})
	lower := make([]string, 0, len(names))
	for _, n := range names {
		if n != "" {
			lower = append(lower, strings.ToLower(n))
		}
	}
	ok = true
	v.mu.Lock()
	v.members[id] = &member{fd: fd, nic: nic, ip: ip, names: lower}
	v.mu.Unlock()
	return func() { v.detach(id) }, nil
}

func (v *vnet) detach(id string) {
	v.mu.Lock()
	m := v.members[id]
	delete(v.members, id)
	v.mu.Unlock()
	if m == nil {
		return
	}
	v.st.RemoveRoutes(func(r tcpip.Route) bool { return r.NIC == m.nic })
	_ = v.st.RemoveNIC(m.nic) // stops reading the descriptor
	_ = closeFD(m.fd)
}

// lookup resolves a name on the network (container names and aliases).
func (v *vnet) lookup(name string) []netip.Addr {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []netip.Addr
	for _, m := range v.members {
		for _, n := range m.names {
			if n == name {
				out = append(out, m.ip)
				break
			}
		}
	}
	return out
}

func (v *vnet) isMember(ip netip.Addr) bool {
	_, ok := v.memberNIC(ip)
	return ok
}

// memberNIC returns the NIC of the container holding an address.
func (v *vnet) memberNIC(ip netip.Addr) (tcpip.NICID, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, m := range v.members {
		if m.ip == ip {
			return m.nic, true
		}
	}
	return 0, false
}

var allNets = netip.MustParsePrefix(netBase)

// elsewhere reports whether an address belongs to another capivaraflow network:
// networks are isolated from each other, so it is never relayed.
func (v *vnet) elsewhere(ip netip.Addr) bool {
	return allNets.Contains(ip) && !v.prefix.Contains(ip)
}

// blocked are destinations a container may not reach through the server:
// the server's loopback and link-local addresses (cloud metadata), whatever
// the configuration says. The rest of the outside follows the outbound policy
// (netguard.CheckContainer).
func blocked(ip netip.Addr) bool {
	return ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() || !ip.Is4()
}

func (v *vnet) handleTCP(r *tcp.ForwarderRequest) {
	id := r.ID()
	dst := id.Local
	var out net.Conn
	var err error
	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	defer cancel()
	switch {
	case dst.Addr() == v.gw || blocked(dst.Addr()) || v.elsewhere(dst.Addr()):
		err = errors.New("refused")
	case v.prefix.Contains(dst.Addr()):
		if !v.isMember(dst.Addr()) {
			err = errors.New("no such container")
			break
		}
		out, err = gonet.DialContextTCP(ctx, v.st, tcpip.FullAddress{Addr: dst.Addr(), Port: dst.Port()}, ipv4.ProtocolNumber)
	default:
		if err = netguard.CheckContainer(ctx, "tcp", dst); err != nil {
			break
		}
		var d net.Dialer
		out, err = d.DialContext(ctx, "tcp4", dst.String())
	}
	if err != nil {
		r.Complete(true)
		return
	}
	var wq waiter.Queue
	ep, terr := r.CreateEndpoint(&wq)
	if terr != nil {
		r.Complete(true)
		out.Close()
		return
	}
	r.Complete(false)
	in := gonet.NewTCPConn(&wq, ep)
	go func() {
		defer in.Close()
		defer out.Close()
		pipe(in, out)
	}()
}

// handleUDP takes the first datagram of a new flow (a source and
// destination address and port pair the stack has no endpoint for yet).
// Returning true without creating an endpoint drops it.
func (v *vnet) handleUDP(r *udp.ForwarderRequest) bool {
	id := r.ID()
	dst := id.Local
	toDNS := dst.Addr() == v.gw && dst.Port() == 53
	var peer tcpip.NICID
	switch {
	case blocked(dst.Addr()) || v.elsewhere(dst.Addr()) || (dst.Addr() == v.gw && !toDNS):
		return true
	case v.prefix.Contains(dst.Addr()) && !toDNS:
		nic, ok := v.memberNIC(dst.Addr())
		if !ok || dst.Addr() == id.Remote.Addr() {
			return true
		}
		peer = nic
	case !toDNS && netguard.CheckContainer(context.Background(), "udp", dst) != nil:
		return true
	}
	if v.udpFlows.Add(1) > maxUDPFlows {
		v.udpFlows.Add(-1)
		return true // full: dropped, the sender retries or gives up
	}
	started := false
	defer func() {
		if !started {
			v.udpFlows.Add(-1)
		}
	}()
	var out net.Conn
	if peer != 0 {
		c, err := v.dialPeerUDP(peer, id.Remote, dst)
		if err != nil {
			return true
		}
		out = c
	}
	var wq waiter.Queue
	ep, terr := r.CreateEndpoint(&wq)
	if terr != nil {
		if out != nil {
			out.Close()
		}
		return true
	}
	in := gonet.NewUDPConn(&wq, ep)
	if toDNS {
		started = true
		go func() {
			defer v.udpFlows.Add(-1)
			v.serveDNS(in)
		}()
		return true
	}
	if out == nil {
		c, err := net.Dial("udp4", dst.String())
		if err != nil {
			in.Close()
			return true
		}
		out = c
	}
	started = true
	go func() {
		defer v.udpFlows.Add(-1)
		relayUDP(in, out)
	}()
	return true
}

// dialPeerUDP opens the endpoint that faces the receiving container (on its
// NIC) as the sender, so the receiver sees the sender's own address and
// port, and its replies to them come back here. Address and port reuse let
// one sender port talk to many peers, one endpoint per pair.
func (v *vnet) dialPeerUDP(nic tcpip.NICID, from, to netip.AddrPort) (*gonet.UDPConn, error) {
	var wq waiter.Queue
	ep, terr := v.st.NewEndpoint(udp.ProtocolNumber, ipv4.ProtocolNumber, &wq)
	if terr != nil {
		return nil, errors.New(terr.String())
	}
	so := ep.SocketOptions()
	so.SetReuseAddress(true)
	so.SetReusePort(true)
	if terr = so.SetBindToDevice(int32(nic)); terr == nil {
		terr = ep.Bind(tcpip.FullAddress{NIC: nic, Addr: from.Addr(), Port: from.Port()})
	}
	if terr == nil {
		terr = ep.Connect(tcpip.FullAddress{NIC: nic, Addr: to.Addr(), Port: to.Port()})
	}
	if terr != nil {
		ep.Close()
		return nil, errors.New(terr.String())
	}
	return gonet.NewUDPConn(&wq, ep), nil
}

// relayUDP copies datagrams both ways until the flow has been idle (no
// datagram in either direction) for udpIdle, so a one-way flow such as logs
// or metrics lives as long as it sends. A refused datagram (nothing
// listening yet) does not end the flow.
func relayUDP(in, out net.Conn) {
	defer in.Close()
	defer out.Close()
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		defer func() { done <- struct{}{} }()
		buf := make([]byte, 65535)
		for {
			_ = src.SetReadDeadline(time.Now().Add(udpIdle))
			n, err := src.Read(buf)
			if err != nil {
				var ne net.Error
				switch {
				case errors.As(err, &ne) && ne.Timeout():
					if time.Since(time.Unix(0, last.Load())) < udpIdle {
						continue
					}
					return
				case refused(err):
					continue
				}
				return
			}
			last.Store(time.Now().UnixNano())
			_, _ = dst.Write(buf[:n]) // a datagram that cannot be sent is lost, as UDP allows
		}
	}
	go cp(out, in)
	go cp(in, out)
	<-done
}

// refused reports an ICMP port unreachable answer to an earlier datagram,
// from the host's sockets or from the stack's.
func refused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || strings.Contains(err.Error(), "refused")
}

// serveDNS answers the queries of one container flow to the gateway.
func (v *vnet) serveDNS(c *gonet.UDPConn) {
	defer c.Close()
	buf := make([]byte, 4096)
	for {
		_ = c.SetReadDeadline(time.Now().Add(udpIdle))
		n, err := c.Read(buf)
		if err != nil {
			return
		}
		q := append([]byte(nil), buf[:n]...)
		if ans := v.answer(q); ans != nil {
			_, _ = c.Write(ans)
		}
	}
}

// answer resolves a DNS query: names of the network here, the rest by the
// server's resolvers.
func (v *vnet) answer(q []byte) []byte {
	name, qtype, end, ok := parseQuestion(q)
	if !ok {
		return nil
	}
	if ips := v.lookup(name); len(ips) > 0 {
		if qtype != 1 { // only A records; say there is nothing else
			return dnsReply(q, end, nil)
		}
		return dnsReply(q, end, ips)
	}
	return forwardDNS(q)
}

// parseQuestion reads the first question of a query.
func parseQuestion(q []byte) (name string, qtype uint16, end int, ok bool) {
	if len(q) < 12 || q[2]&0x80 != 0 || q[4] != 0 || q[5] != 1 {
		return "", 0, 0, false
	}
	var labels []string
	i := 12
	for {
		if i >= len(q) {
			return "", 0, 0, false
		}
		l := int(q[i])
		i++
		if l == 0 {
			break
		}
		if l > 63 || i+l > len(q) {
			return "", 0, 0, false
		}
		labels = append(labels, string(q[i:i+l]))
		i += l
	}
	if i+4 > len(q) {
		return "", 0, 0, false
	}
	qtype = uint16(q[i])<<8 | uint16(q[i+1])
	return strings.Join(labels, "."), qtype, i + 4, true
}

// dnsReply answers a query with A records (none: an empty answer).
func dnsReply(q []byte, end int, ips []netip.Addr) []byte {
	out := append([]byte(nil), q[:end]...)
	out[2] = 0x84 | (q[2] & 0x01) // response, authoritative, keep RD
	out[3] = 0x80                 // recursion available, no error
	out[6], out[7] = byte(len(ips)>>8), byte(len(ips))
	out[8], out[9], out[10], out[11] = 0, 0, 0, 0
	for _, ip := range ips {
		a := ip.As4()
		out = append(out, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 5, 0, 4, a[0], a[1], a[2], a[3])
	}
	return out
}

var (
	resolversOnce sync.Once
	resolvers     []string
)

// hostResolvers lists the server's DNS servers (the capivaraflow process can
// reach a loopback stub such as systemd-resolved's).
func hostResolvers() []string {
	resolversOnce.Do(func() {
		raw, _ := os.ReadFile("/etc/resolv.conf")
		for _, l := range strings.Split(string(raw), "\n") {
			f := strings.Fields(l)
			if len(f) >= 2 && f[0] == "nameserver" {
				if ip, err := netip.ParseAddr(f[1]); err == nil && ip.Is4() {
					resolvers = append(resolvers, net.JoinHostPort(f[1], "53"))
				}
			}
		}
		if len(resolvers) == 0 {
			resolvers = []string{"1.1.1.1:53"}
		}
	})
	return resolvers
}

func forwardDNS(q []byte) []byte {
	for _, srv := range hostResolvers() {
		c, err := net.DialTimeout("udp", srv, dnsTimeout)
		if err != nil {
			continue
		}
		_ = c.SetDeadline(time.Now().Add(dnsTimeout))
		if _, err := c.Write(q); err != nil {
			c.Close()
			continue
		}
		buf := make([]byte, 4096)
		n, err := c.Read(buf)
		c.Close()
		if err == nil && n >= 12 {
			return buf[:n]
		}
	}
	// SERVFAIL
	if len(q) < 12 {
		return nil
	}
	out := append([]byte(nil), q...)
	out[2] |= 0x80
	out[3] = 0x82
	return out
}

// requestTun asks a container's init for its eth0 descriptor.
func requestTun(dir string) (int, error) {
	var lastErr error
	for range 100 { // init opens ctl.sock right after it starts
		fd, err := askFD(dir, "tun\n")
		if err == nil {
			return fd, nil
		}
		lastErr = err
		time.Sleep(20 * time.Millisecond)
	}
	return -1, fmt.Errorf("container network: %w", lastErr)
}

// attachNetwork connects a running container to its named network and
// registers its detach as a closer.
func (n *Native) attachNetwork(c *native) error {
	ip, err := netip.ParsePrefix(c.netAddrs.Address)
	if err != nil {
		return fmt.Errorf("container network: %w", err)
	}
	v, err := n.nets.get(c.Spec.Network)
	if err != nil {
		return err
	}
	fd, err := requestTun(c.dir)
	if err != nil {
		return err
	}
	names := append([]string{c.Name, c.Spec.Hostname}, c.Spec.Aliases...)
	detach, err := v.attach(c.ID, fd, ip.Addr(), names)
	if err != nil {
		_ = closeFD(fd)
		return err
	}
	n.mu.Lock()
	c.closers = append(c.closers, closerFunc(detach))
	n.mu.Unlock()
	return nil
}

type closerFunc func()

func (f closerFunc) Close() error { f(); return nil }

// takenAddrs lists the addresses containers of a network hold.
func (n *Native) takenAddrs(network string) map[netip.Addr]bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := map[netip.Addr]bool{}
	for _, c := range n.ctrs {
		if c.Spec.Network == network && c.netAddrs.Address != "" {
			if p, err := netip.ParsePrefix(c.netAddrs.Address); err == nil {
				out[p.Addr()] = true
			}
		}
	}
	return out
}

func closeFD(fd int) error { return syscall.Close(fd) }

// askFD sends a request to a container's init over ctl.sock and receives
// the descriptor it answers with.
func askFD(dir, req string) (int, error) {
	d, err := os.Open(dir)
	if err != nil {
		return -1, err
	}
	defer d.Close()
	conn, err := net.Dial("unix", fmt.Sprintf("/proc/self/fd/%d/ctl.sock", d.Fd()))
	if err != nil {
		return -1, err
	}
	defer conn.Close()
	uc := conn.(*net.UnixConn)
	_ = uc.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(uc, req); err != nil {
		return -1, err
	}
	buf := make([]byte, 512)
	oob := make([]byte, syscall.CmsgSpace(4))
	nb, noob, _, _, err := uc.ReadMsgUnix(buf, oob)
	if err != nil {
		return -1, err
	}
	if noob == 0 {
		return -1, errors.New(strings.TrimSpace(strings.TrimPrefix(string(buf[:nb]), "error ")))
	}
	msgs, err := syscall.ParseSocketControlMessage(oob[:noob])
	if err != nil || len(msgs) == 0 {
		return -1, errors.New("bad answer from container")
	}
	fds, err := syscall.ParseUnixRights(&msgs[0])
	if err != nil || len(fds) == 0 {
		return -1, errors.New("bad answer from container")
	}
	for _, extra := range fds[1:] {
		_ = syscall.Close(extra)
	}
	return fds[0], nil
}

// NetworkSubnet is the subnet of a named network, if it has one yet.
func (n *Native) NetworkSubnet(name string) string {
	n.nets.mu.Lock()
	defer n.nets.mu.Unlock()
	return n.nets.saved[name]
}
