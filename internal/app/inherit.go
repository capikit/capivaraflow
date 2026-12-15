package app

import (
	"net"
	"os"
	"strconv"
	"sync"
)

// Listeners handed over by the service manager (systemd socket activation:
// LISTEN_PID, LISTEN_FDS; descriptors start at 3). The manager keeps the
// ports open while capivaraflow restarts, so a connection made in those
// seconds waits for the new process instead of being refused.
var inherited = struct {
	once   sync.Once
	mu     sync.Mutex
	byPort map[string]net.Listener
}{}

func loadInherited() {
	inherited.byPort = map[string]net.Listener{}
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
		_, port, err := net.SplitHostPort(ln.Addr().String())
		if err != nil {
			ln.Close()
			continue
		}
		inherited.byPort[port] = ln
	}
}

// listen gives the listener for addr: the one the service manager holds for
// that port, when there is one, or a new one.
func listen(addr string) (net.Listener, error) {
	inherited.once.Do(loadInherited)
	if _, port, err := net.SplitHostPort(addr); err == nil {
		inherited.mu.Lock()
		ln, ok := inherited.byPort[port]
		delete(inherited.byPort, port)
		inherited.mu.Unlock()
		if ok {
			return ln, nil
		}
	}
	return net.Listen("tcp", addr)
}
