package cli

import (
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/engine"
)

// The role command connects to the server's socket and stays until the
// server closes it; without a socket it says who starts it.
func TestAssistantRoleCommandConnects(t *testing.T) {
	cmd := roleCmd()
	cmd.SetArgs([]string{"assistant"})
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	if err := cmd.Execute(); err == nil {
		t.Fatal("no socket was accepted")
	}

	sock := filepath.Join(t.TempDir(), "a.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	as := agent.NewAssistants(slog.New(slog.NewTextHandler(io.Discard, nil)))
	go as.Serve(l)
	done := make(chan error, 1)
	go func() {
		cmd := roleCmd()
		cmd.SetArgs([]string{"assistant", "--socket", sock, "--outbound-allow", "127.0.0.1", "--outbound-served", "443-443"})
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		done <- cmd.Execute()
	}()
	for i := 0; !as.Connected(); i++ {
		if i > 300 {
			t.Fatal("the role did not connect")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The server going away ends the role's process.
	l.Close()
	as.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the role kept running after the server closed its link")
	}
}

// The worker role connects the same way and ends with the server's link.
func TestWorkerRoleCommandConnects(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "w.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ws := engine.NewWorkers(slog.New(slog.NewTextHandler(io.Discard, nil)))
	go ws.Serve(l)
	done := make(chan error, 1)
	go func() {
		cmd := roleCmd()
		cmd.SetArgs([]string{"worker", "--socket", sock})
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		done <- cmd.Execute()
	}()
	for i := 0; !ws.Connected(); i++ {
		if i > 300 {
			t.Fatal("the role did not connect")
		}
		time.Sleep(10 * time.Millisecond)
	}
	ws.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the role kept running after the server closed its link")
	}
	for _, args := range [][]string{{"worker"}, {"worker", "--socket", sock, "--outbound-allow", "not an address"}, {"worker", "--socket", sock, "--outbound-served", "https"}, {"worker", "--socket", sock + ".none"}} {
		cmd := roleCmd()
		cmd.SetArgs(args)
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		if err := cmd.Execute(); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
}
