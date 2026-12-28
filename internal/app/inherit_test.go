package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"
)

// handOver puts a listener at addr in the place of one systemd hands over.
func handOver(t *testing.T, addr string) (port string) {
	t.Helper()
	inherited.once.Do(loadInherited)
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	inherited.mu.Lock()
	inherited.held = append(inherited.held, ln)
	inherited.mu.Unlock()
	t.Cleanup(func() {
		ln.Close()
		inherited.mu.Lock()
		inherited.held = nil
		inherited.mu.Unlock()
	})
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	return port
}

// says answers "hello" to whoever connects to ln.
func says(ln net.Listener) {
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			io.WriteString(c, "hello")
			c.Close()
		}
	}()
}

// ask connects to addr and gives what it says; it fails when nothing comes.
func ask(t *testing.T, addr string) string {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	b, err := io.ReadAll(c)
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		t.Fatalf("%s leaves whoever connects waiting", addr)
	}
	return string(b)
}

func TestListenInherits(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))

	// The same address: the one that was handed over, without a word.
	port := handOver(t, "127.0.0.1:0")
	ln, err := listen("127.0.0.1:"+port, log)
	if err != nil {
		t.Fatal(err)
	}
	says(ln)
	if got := ask(t, "127.0.0.1:"+port); got != "hello" || out.Len() > 0 {
		t.Errorf("said %q, logged %q", got, out.String())
	}

	// The settings now say this machine only, and the port is still held
	// for every address: it answers at the first alone.
	port = handOver(t, "0.0.0.0:0")
	if ln, err = listen("127.0.0.1:"+port, log); err != nil {
		t.Fatal(err)
	}
	says(ln)
	if got := ask(t, "127.0.0.1:"+port); got != "hello" {
		t.Errorf("at the address of the settings it says %q", got)
	}
	if got := ask(t, "127.0.0.2:"+port); got != "" {
		t.Errorf("at another address it says %q", got)
	}
	if !strings.Contains(out.String(), "sudo capi local restart") || !strings.Contains(out.String(), "kept=0.0.0.0:"+port) {
		t.Errorf("logged %q", out.String())
	}

	// The other way round it goes on where it was.
	port = handOver(t, "127.0.0.1:0")
	if ln, err = listen("0.0.0.0:"+port, log); err != nil {
		t.Fatal(err)
	}
	says(ln)
	if got := ask(t, "127.0.0.1:"+port); got != "hello" {
		t.Errorf("it says %q", got)
	}

	// A port somebody else has is still an error, and so is a wrong address.
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := listen(other.Addr().String(), log); !errors.Is(err, syscall.EADDRINUSE) {
		t.Errorf("a port that is taken: %v", err)
	}
	if _, err := listen("127.0.0.1:no", log); err == nil {
		t.Error("a port that is no port")
	}
}

// A port that is no longer in the settings does not leave people waiting.
func TestRefuseInherited(t *testing.T) {
	var out bytes.Buffer
	port := handOver(t, "127.0.0.1:0")
	ctx, stop := context.WithCancel(context.Background())
	refuseInherited(ctx, slog.New(slog.NewTextHandler(&out, nil)))
	if got := ask(t, "127.0.0.1:"+port); got != "" {
		t.Errorf("the old port says %q", got)
	}
	if !strings.Contains(out.String(), "sudo capi local restart") || !strings.Contains(out.String(), port) {
		t.Errorf("logged %q", out.String())
	}
	stop()
	for range 100 {
		c, err := net.Dial("tcp", "127.0.0.1:"+port)
		if err != nil {
			return
		}
		c.Close()
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the port is still open after the server ended")
}
