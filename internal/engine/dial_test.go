package engine

import (
	"context"
	"net"
	"strconv"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/netguard"
	"capivaraflow/internal/nodes"
)

// Only a single-label name that is not this machine can be an application.
func TestAppName(t *testing.T) {
	for host, want := range map[string]bool{
		"clientes-postgres": true, "db": true,
		"localhost": false, "127.0.0.1": false, "::1": false, "db.example.com": false, "": false,
	} {
		if got := appName(host); got != want {
			t.Errorf("appName(%q) = %v, want %v", host, got, want)
		}
	}
}

// fakeServices knows one application, "web", and dials it through the
// private network (here: a pipe).
type fakeServices struct {
	nodes.Services
	dialed string
}

func (f *fakeServices) Get(_ context.Context, _, name string) (domain.Service, error) {
	if name == "web" {
		return domain.Service{Name: name}, nil
	}
	return domain.Service{}, domain.ErrNotFound
}

func (f *fakeServices) DialService(_ context.Context, _, name string, port int) (net.Conn, error) {
	f.dialed = net.JoinHostPort(name, strconv.Itoa(port))
	a, b := net.Pipe()
	b.Close()
	return a, nil
}

// A step reaches an application by its name, and nothing on this machine or
// the cloud's metadata address through the host's network.
func TestStepDialIsGuarded(t *testing.T) {
	restore := netguard.Swap(netguard.Config{})
	defer restore()
	svc := &fakeServices{}
	c := &nodeContext{ctx: context.Background(), eng: &Engine{opts: Options{Services: svc}}, ex: &domain.Execution{WorkspaceID: "w1"}}
	conn, err := c.Dial(context.Background(), "web:8080")
	if err != nil || svc.dialed != "web:8080" {
		t.Fatalf("application by name: %v, dialed %q", err, svc.dialed)
	}
	conn.Close()
	for _, addr := range []string{"127.0.0.1:7731", "localhost:7731", "[::1]:7731", "169.254.169.254:80", "[::ffff:127.0.0.1]:7731", "10.0.0.1:80"} {
		if conn, err := c.Dial(context.Background(), addr); !netguard.IsBlocked(err) {
			if conn != nil {
				conn.Close()
			}
			t.Errorf("%s: %v", addr, err)
		}
	}
}
