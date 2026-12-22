package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/config"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

// A role's process gets none of the server's settings or secrets.
func TestRoleEnvDropsTheServersSettings(t *testing.T) {
	// The providers' own variables the settings read are secrets too.
	env := []string{"PATH=/bin", "CAPIVARAFLOW_MASTER_KEY=secret"}
	for _, name := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "NVIDIA_API_KEY", "OPENAI_BASE_URL", "OLLAMA_BASE_URL"} {
		env = append(env, name+"=set")
	}
	got := roleEnv(append(env, "HOME=/h", "CAPIVARAFLOW_DATA_DIR=/d"))
	if strings.Join(got, " ") != "PATH=/bin HOME=/h" {
		t.Fatalf("environment: %v", got)
	}
	var lines []string
	logLines(strings.NewReader("one\n\n  two  \n"), func(l string) { lines = append(lines, l) })
	if strings.Join(lines, "|") != "one|two" {
		t.Fatalf("lines: %v", lines)
	}
	if s := roleSocket("/data", "assistant"); s != "/data/run/assistant.sock" {
		t.Fatal(s)
	}
}

// The server listens for the assistant process and starts it; a program
// that fails is reported, and stopping closes the socket.
func TestAssistantRoleListensAndStartsTheProcess(t *testing.T) {
	dir := t.TempDir()
	a := &App{Cfg: &config.Config{DataDir: dir, OutboundAllow: []string{"10.0.0.1"}, OutboundAllowPrivate: true},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Agent: agent.New(nil, nil, nil, eventbus.New(), slog.New(slog.NewTextHandler(io.Discard, nil)))}
	roleExecutable = func() (string, error) { return "/bin/false", nil }
	defer func() { roleExecutable = os.Executable }()
	ctx, cancel := context.WithCancel(context.Background())
	if err := a.startAssistantRole(ctx); err != nil {
		t.Fatal(err)
	}
	sock := roleSocket(dir, "assistant")
	if fi, err := os.Stat(sock); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the socket: %v %v", fi, err)
	}
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("the socket does not accept: %v", err)
	}
	c.Close()
	// A program that is not capi ends at once, with an error.
	if err := a.runRoleProcess(ctx, "/bin/false", "assistant", sock); err == nil {
		t.Fatal("a failing program was not reported")
	}
	cancel()
	for i := 0; ; i++ {
		if _, err := os.Stat(sock); os.IsNotExist(err) {
			break
		}
		if i > 300 {
			t.Fatal("the socket stayed after the server stopped")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The worker role listens the same way and hands the engine its link.
func TestWorkerRoleListens(t *testing.T) {
	dir := t.TempDir()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &App{Cfg: &config.Config{DataDir: dir}, Log: quiet,
		Engine: engine.New(nodes.NewRegistry(), script.New(time.Second), nil, eventbus.New(), nil, nil, engine.Options{}, quiet)}
	roleExecutable = func() (string, error) { return "/bin/false", nil }
	defer func() { roleExecutable = os.Executable }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.startWorkerRole(ctx); err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("unix", roleSocket(dir, "worker"))
	if err != nil {
		t.Fatalf("the socket does not accept: %v", err)
	}
	c.Close()
	// A folder that cannot be made is reported, not ignored.
	a.Cfg.DataDir = "/proc/none"
	if err := a.startWorkerRole(ctx); err == nil {
		t.Fatal("a socket in a folder that cannot exist was accepted")
	}
	if err := a.startAssistantRole(ctx); err == nil {
		t.Fatal("a socket in a folder that cannot exist was accepted")
	}
}
