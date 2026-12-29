package native

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/emersion/go-imap/backend/memory"
	"github.com/emersion/go-imap/server"
	"github.com/go-sql-driver/mysql"
)

// closedPort is an address of this machine where nobody listens.
func closedPort(t *testing.T) (host, port string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	host, port, _ = net.SplitHostPort(l.Addr().String())
	return host, port
}

// A connection is tried by signing in with it: it works, or the answer says
// whether the login or the address is what to look at.
func TestTryConnections(t *testing.T) {
	mailHost, mailPort, _ := mailServer(t)
	_, sshCred := testSSHServer(t)
	sshWrong := map[string]any{}
	for k, v := range sshCred {
		sshWrong[k] = v
	}
	sshWrong["password"] = "another"
	red := miniredis.RunT(t)
	red.RequireAuth("test-only")
	box := server.New(memory.New())
	box.AllowInsecureAuth = true
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = box.Serve(l) }()
	t.Cleanup(func() { _ = box.Close() })
	_, boxPort, _ := net.SplitHostPort(l.Addr().String())
	host, port := closedPort(t)

	for _, c := range []struct {
		name, typ string
		cred      map[string]any
		trouble   string // "ok": it works
	}{
		{"e-mail", "smtp", map[string]any{"host": mailHost, "port": mailPort, "security": "none"}, "ok"},
		{"e-mail, nobody there", "smtp", map[string]any{"host": host, "port": port}, "address"},
		{"mailbox", "imap", map[string]any{"host": "127.0.0.1", "port": boxPort, "username": "username", "password": "password", "security": "none"}, "ok"},
		{"mailbox, wrong password", "imap", map[string]any{"host": "127.0.0.1", "port": boxPort, "username": "username", "password": "another", "security": "none"}, "login"},
		{"another computer", "ssh", sshCred, "ok"},
		{"another computer, wrong password", "ssh", sshWrong, "login"},
		{"Redis", "redis", map[string]any{"host": red.Host(), "port": red.Port(), "password": "test-only"}, "ok"},
		{"Redis, wrong password", "redis", map[string]any{"host": red.Host(), "port": red.Port(), "password": "another"}, "login"},
		{"Redis, no address", "redis", map[string]any{}, ""},
		{"PostgreSQL, nobody there", "postgres", map[string]any{"host": host, "port": port, "database": "shop", "user": "ana", "password": "test-only", "insecure": true}, "address"},
		{"MySQL, nobody there", "mysql", map[string]any{"host": host, "port": port, "database": "shop", "user": "ana", "password": "test-only"}, "address"},
		{"MySQL, no address", "mysql", map[string]any{}, ""},
		{"MongoDB, not an address", "mongodb", map[string]any{"uri": "shop.example.com"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			err := Try(ctx, c.typ, c.cred, plainDial)
			switch {
			case c.trouble == "ok" && err != nil:
				t.Fatal(err)
			case c.trouble != "ok" && err == nil:
				t.Fatal("it worked")
			case err != nil && Trouble(err) != c.trouble:
				t.Errorf("trouble %q for %v, want %q", Trouble(err), err, c.trouble)
			}
		})
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := Try(ctx, "mongodb", map[string]any{"uri": "mongodb://" + net.JoinHostPort(host, port)}, plainDial); err == nil || Trouble(err) != "address" {
		t.Errorf("MongoDB with nobody there: %v", err)
	}
	if CanTry("httpBearer") || Try(ctx, "httpBearer", nil, plainDial) == nil {
		t.Error("a key for any address cannot be tried by itself")
	}
}

func TestTroubleOfAConnection(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{&mysql.MySQLError{Number: 1045, Message: "Access denied for user"}, "login"},
		{&mysql.MySQLError{Number: 1049, Message: "Unknown database"}, ""},
		{errors.New("FATAL: password authentication failed for user (SQLSTATE=28P01)"), "login"},
		{&net.DNSError{Err: "no such host", Name: "mail.example.com"}, "address"},
		{context.DeadlineExceeded, "address"},
		{errors.New("something else"), ""},
	} {
		if got := Trouble(c.err); got != c.want {
			t.Errorf("Trouble(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}

// Only the types the server can try say so, and it knows how for each.
func TestConnectionTypesThatCanBeTried(t *testing.T) {
	var with []string
	for _, ct := range Credentials() {
		if ct.Tests {
			with = append(with, ct.Name)
		}
	}
	if got := strings.Join(with, " "); got != "ssh postgres mysql smtp imap redis mongodb" {
		t.Errorf("types that can be tried: %s", got)
	}
}

func TestThePortOfTheMailServer(t *testing.T) {
	for _, c := range []struct {
		cred map[string]any
		want string
	}{
		{map[string]any{}, "587"},
		{map[string]any{"security": "starttls"}, "587"},
		{map[string]any{"security": "tls", "port": ""}, "465"},
		{map[string]any{"security": "tls", "port": float64(2465)}, "2465"},
	} {
		if got := smtpPort(c.cred); got != c.want {
			t.Errorf("%v: %s, want %s", c.cred, got, c.want)
		}
	}
}
