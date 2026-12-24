package netguard

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestClassify(t *testing.T) {
	restore := Swap(Config{})
	defer restore()
	ctx := context.Background()
	for _, c := range []struct {
		ip, kind string
	}{
		{"127.0.0.1", "loopback"},
		{"127.1.2.3", "loopback"},
		{"::1", "loopback"},
		{"::ffff:127.0.0.1", "loopback"},
		{"0.0.0.0", "unspecified"},
		{"0.1.2.3", "unspecified"},
		{"::", "unspecified"},
		{"169.254.169.254", "link-local"},
		{"::ffff:169.254.169.254", "link-local"},
		{"fe80::1", "link-local"},
		{"224.0.0.1", "multicast"},
		{"ff02::1", "multicast"},
		{"255.255.255.255", "multicast"},
		{"10.1.2.3", "private"},
		{"172.16.0.1", "private"},
		{"192.168.1.1", "private"},
		{"::ffff:192.168.1.1", "private"},
		{"fd00::1", "private"},
		{"100.64.0.1", "private"},
	} {
		err := Check(ctx, "", netip.AddrPortFrom(netip.MustParseAddr(c.ip), 443))
		var b *BlockedError
		if !errors.As(err, &b) || b.Kind != c.kind {
			t.Errorf("%s: got %v, want %s", c.ip, err, c.kind)
		}
	}
	for _, ip := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111", "203.0.113.5"} {
		if err := Check(ctx, "", netip.AddrPortFrom(netip.MustParseAddr(ip), 443)); err != nil {
			t.Errorf("%s refused: %v", ip, err)
		}
	}
}

func TestMessagesNameTheKey(t *testing.T) {
	restore := Swap(Config{})
	defer restore()
	err := Check(context.Background(), "", netip.AddrPortFrom(netip.MustParseAddr("192.168.0.10"), 443))
	if err == nil || !strings.Contains(err.Error(), "blocked") || !strings.Contains(err.Error(), "outbound.allow_private") {
		t.Fatalf("private: %v", err)
	}
	err = Check(context.Background(), "localhost", netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), 443))
	if err == nil || !strings.Contains(err.Error(), "outbound.allow") || strings.Contains(err.Error(), "allow_private") || !strings.Contains(err.Error(), "localhost") {
		t.Fatalf("loopback: %v", err)
	}
}

func TestAllowPrivateAndAllowList(t *testing.T) {
	ctx := context.Background()
	restore := Swap(Config{AllowPrivate: true})
	if err := Check(ctx, "", netip.AddrPortFrom(netip.MustParseAddr("10.0.0.5"), 443)); err != nil {
		t.Errorf("allow_private: %v", err)
	}
	if err := Check(ctx, "", netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), 443)); err == nil {
		t.Error("allow_private must not open loopback")
	}
	if err := Check(ctx, "", netip.AddrPortFrom(netip.MustParseAddr("169.254.169.254"), 443)); err == nil {
		t.Error("allow_private must not open the metadata address")
	}
	restore()

	restore = Swap(Config{Allow: []string{"192.168.10.0/24", "127.0.0.1", "ollama.lan"},
		Lookup: func(_ context.Context, host string) ([]netip.Addr, error) {
			if host == "ollama.lan" {
				return []netip.Addr{netip.MustParseAddr("10.9.9.9")}, nil
			}
			return nil, errors.New("no such host")
		}})
	defer restore()
	for _, ip := range []string{"192.168.10.7", "127.0.0.1", "::ffff:127.0.0.1", "10.9.9.9"} {
		if err := Check(ctx, "", netip.AddrPortFrom(netip.MustParseAddr(ip), 443)); err != nil {
			t.Errorf("%s should be allowed: %v", ip, err)
		}
	}
	for _, ip := range []string{"192.168.11.7", "127.0.0.2", "10.9.9.8"} {
		if err := Check(ctx, "", netip.AddrPortFrom(netip.MustParseAddr(ip), 443)); err == nil {
			t.Errorf("%s should be refused", ip)
		}
	}
}

func TestConfigureRejectsBadEntries(t *testing.T) {
	if err := Validate([]string{"10.0.0.0/8", "::1", "my-host.lan", "[::1]"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"10.0.0.0/33", "http://x", "a b"} {
		if err := Validate([]string{bad}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// lookupAll makes every name in names resolve to addr.
func lookupAll(names map[string]string) func(context.Context, string) ([]netip.Addr, error) {
	return func(_ context.Context, host string) ([]netip.Addr, error) {
		if a, ok := names[host]; ok {
			return []netip.Addr{netip.MustParseAddr(a)}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
}

func TestDialRefuses(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	restore := Swap(Config{Lookup: lookupAll(map[string]string{"localhost": "127.0.0.1", "rebind.example": "127.0.0.1"})})
	defer restore()
	ctx := context.Background()
	for _, host := range []string{"127.0.0.1", "::1", "169.254.169.254", "localhost", "rebind.example", "::ffff:127.0.0.1"} {
		c, err := DialContext(ctx, "tcp", net.JoinHostPort(host, port))
		if err == nil {
			c.Close()
			t.Errorf("%s: connected", host)
			continue
		}
		if !IsBlocked(err) {
			t.Errorf("%s: %v is not a refusal", host, err)
		}
	}
	// The system resolver also says localhost is loopback.
	restore2 := Swap(Config{})
	defer restore2()
	if _, err := DialContext(ctx, "tcp", net.JoinHostPort("localhost", port)); !IsBlocked(err) {
		t.Errorf("localhost through the system resolver: %v", err)
	}
	// A *net.Dialer from Dialer checks on the socket.
	if _, err := Dialer(time.Second).DialContext(ctx, "tcp", ln.Addr().String()); !IsBlocked(err) {
		t.Errorf("Dialer: %v", err)
	}
}

func TestDialAllowsListed(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := ln.Accept(); err == nil {
			c.Close()
		}
	}()
	restore := Swap(Config{Allow: []string{"127.0.0.0/8"}})
	defer restore()
	c, err := DialContext(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("allow-listed CIDR: %v", err)
	}
	c.Close()
}

func TestDialAllowsPublic(t *testing.T) {
	// The policy lets a public address through; whether it answers is
	// another matter, so only the refusal is checked.
	restore := Swap(Config{Lookup: lookupAll(map[string]string{"public.example": "203.0.113.10"})})
	defer restore()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := DialContext(ctx, "tcp", "public.example:9"); IsBlocked(err) {
		t.Fatalf("public address refused: %v", err)
	}
	if _, err := DialContext(ctx, "tcp", "203.0.113.10:9"); IsBlocked(err) {
		t.Fatalf("public address refused: %v", err)
	}
}

// A server that is allowed redirects to loopback: the client must refuse
// the second hop.
func TestRedirectToLoopbackIsRefused(t *testing.T) {
	inner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("secret")) }))
	defer inner.Close()
	outer := httptest.NewServer(http.NotFoundHandler())
	defer outer.Close()
	outerAddr := netip.MustParseAddrPort(outer.Listener.Addr().String())
	// "allowed.example" is allow-listed by name and resolves to the outer
	// server; the redirect goes to 127.0.0.1, which is not allowed.
	restore := Swap(Config{Allow: []string{"allowed.example"}, Lookup: lookupAll(map[string]string{"allowed.example": "127.0.0.1"})})
	defer restore()
	// The allowed name resolves to 127.0.0.1, so the redirect goes to
	// another loopback address (127.0.0.2), which nothing allows.
	innerURL := strings.Replace(inner.URL, "127.0.0.1", "127.0.0.2", 1)
	for _, target := range []string{innerURL, "http://169.254.169.254/latest/meta-data/", "http://[::1]:" + itoa(outerAddr.Port()) + "/"} {
		outer.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target, http.StatusFound)
		})
		res, err := Client(5 * time.Second).Get("http://allowed.example:" + itoa(outerAddr.Port()) + "/")
		if err == nil {
			res.Body.Close()
			t.Fatalf("redirect to %s followed: %d", target, res.StatusCode)
		}
		if !IsBlocked(err) {
			t.Fatalf("redirect to %s: not a refusal: %v", target, err)
		}
	}
	// Without the redirect, the allowed host answers.
	outer.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	res, err := Client(5 * time.Second).Get("http://allowed.example:" + itoa(outerAddr.Port()) + "/")
	if err != nil {
		t.Fatalf("allowed host: %v", err)
	}
	res.Body.Close()
}

func itoa(p uint16) string { return strconv.Itoa(int(p)) }

// The server's own public address is closed but for the ports it serves to
// everyone; the administrator can open it, and containers reach the routes
// even where the server has a private address.
func TestOwnAddresses(t *testing.T) {
	ctx := context.Background()
	own := func() []netip.Addr {
		return []netip.Addr{netip.MustParseAddr("203.0.113.5"), netip.MustParseAddr("192.168.1.10")}
	}
	cfg := Config{Own: own, Served: []Ports{{443, 443}, {30000, 30999}}}
	defer Swap(cfg)()
	at := netip.MustParseAddrPort
	for _, c := range []struct {
		network, to     string
		step, container bool
	}{
		{"tcp", "203.0.113.5:443", true, true},
		{"tcp", "203.0.113.5:30500", true, true},
		{"tcp", "203.0.113.5:5432", false, false},
		{"tcp", "[::ffff:203.0.113.5]:22", false, false},
		{"udp", "203.0.113.5:53", false, false},
		{"tcp", "203.0.113.6:5432", true, true}, // another machine
		{"tcp", "192.168.1.10:443", false, true},
		{"udp", "192.168.1.10:443", false, false},
		{"tcp", "192.168.1.10:5432", false, false},
		{"tcp", "192.168.1.20:443", false, false},
		{"tcp", "127.0.0.1:443", false, false},
		{"tcp", "169.254.169.254:80", false, false},
	} {
		if err := Check(ctx, "", at(c.to)); (err == nil) != c.step {
			t.Errorf("a step to %s: %v", c.to, err)
		}
		if err := CheckContainer(ctx, c.network, at(c.to)); (err == nil) != c.container {
			t.Errorf("a container to %s %s: %v", c.network, c.to, err)
		}
	}
	if err := Check(ctx, "", at("203.0.113.5:22")); !IsBlocked(err) || !strings.Contains(err.Error(), "outbound.allow") {
		t.Errorf("the refusal names the key: %v", err)
	}
	cfg.Allow = []string{"203.0.113.5"}
	defer Swap(cfg)()
	if err := Check(ctx, "", at("203.0.113.5:22")); err != nil {
		t.Errorf("opened by the administrator: %v", err)
	}
	if len(systemAddrs()) == 0 || &systemAddrs()[0] != &systemAddrs()[0] {
		t.Error("the machine's addresses are read once and remembered")
	}
}
