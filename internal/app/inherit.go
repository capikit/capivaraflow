package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// Listeners handed over by the service manager (systemd socket activation:
// LISTEN_PID, LISTEN_FDS; descriptors start at 3). The manager keeps the
// ports open while capivaraflow restarts, so a connection made in those
// seconds waits for the new process instead of being refused.
var inherited = struct {
	once sync.Once
	mu   sync.Mutex
	held []net.Listener
}{}

func loadInherited() {
	pid, _ := strconv.Atoi(os.Getenv("LISTEN_PID"))
	n, _ := strconv.Atoi(os.Getenv("LISTEN_FDS"))
	// Not for the processes capivaraflow starts.
	os.Unsetenv("LISTEN_PID")
	os.Unsetenv("LISTEN_FDS")
	os.Unsetenv("LISTEN_FDNAMES")
	if pid != os.Getpid() || n <= 0 {
		return
	}
	for fd := 3; fd < 3+n; fd++ {
		f := os.NewFile(uintptr(fd), "listener")
		ln, err := net.FileListener(f) // a copy, closed on exec
		f.Close()
		if err != nil {
			continue
		}
		if _, ok := ln.Addr().(*net.TCPAddr); !ok {
			ln.Close()
			continue
		}
		inherited.held = append(inherited.held, ln)
	}
}

// takeInherited gives, once, the inherited listener whose address passes ok.
func takeInherited(ok func(have *net.TCPAddr) bool) net.Listener {
	inherited.once.Do(loadInherited)
	inherited.mu.Lock()
	defer inherited.mu.Unlock()
	i := slices.IndexFunc(inherited.held, func(ln net.Listener) bool { return ok(ln.Addr().(*net.TCPAddr)) })
	if i < 0 {
		return nil
	}
	ln := inherited.held[i]
	inherited.held = slices.Delete(inherited.held, i, i+1)
	return ln
}

// listen gives the listener for addr: the one the service manager holds for
// it, when there is one, or a new one.
//
// The manager may hold the port at another address, the one in the settings
// before they changed: only "capi local restart" and "capi local install"
// change what it holds. That listener is used then, for what comes in at addr
// alone, and the log says what to do.
func listen(addr string, log *slog.Logger) (net.Listener, error) {
	want, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		return net.Listen("tcp", addr)
	}
	anywhere := func(ip net.IP) bool { return ip == nil || ip.IsUnspecified() }
	if ln := takeInherited(func(have *net.TCPAddr) bool {
		return have.Port == want.Port && (have.IP.Equal(want.IP) || anywhere(have.IP) && anywhere(want.IP))
	}); ln != nil {
		return ln, nil
	}
	ln, err := net.Listen("tcp", addr)
	if !errors.Is(err, syscall.EADDRINUSE) {
		return ln, err
	}
	old := takeInherited(func(have *net.TCPAddr) bool { return have.Port == want.Port })
	if old == nil {
		return nil, err
	}
	log.Warn("the system still keeps this port at the address it had before; to change it, run: sudo capi local restart", "address", addr, "kept", old.Addr().String())
	if anywhere(want.IP) {
		return old, nil
	}
	return &listenerAt{Listener: old, ip: want.IP}, nil
}

// listenerAt takes only the connections made to ip.
type listenerAt struct {
	net.Listener
	ip net.IP
}

func (l *listenerAt) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if at, ok := c.LocalAddr().(*net.TCPAddr); ok && at.IP.Equal(l.ip) {
			return c, nil
		}
		c.Close()
	}
}

// refuseInherited closes what comes in on the ports the service manager holds
// and no setting names any more, until ctx ends: it keeps them open, so
// whoever connects there would wait for an answer that does not come.
func refuseInherited(ctx context.Context, log *slog.Logger) {
	for {
		ln := takeInherited(func(*net.TCPAddr) bool { return true })
		if ln == nil {
			return
		}
		log.Warn("the system still keeps a port that is no longer in the settings; to let go of it, run: sudo capi local restart", "kept", ln.Addr().String())
		context.AfterFunc(ctx, func() { ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				switch {
				case err == nil:
					c.Close()
				case errors.Is(err, net.ErrClosed):
					return
				default:
					time.Sleep(50 * time.Millisecond) // out of file descriptors and the like
				}
			}
		}()
	}
}
