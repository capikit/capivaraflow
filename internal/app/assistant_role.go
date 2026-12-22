package app

import (
	"bufio"
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"capivaraflow/internal/agent"
)

// roleExecutable is the program a role runs: this binary. Tests replace it
// (a test binary started again would run the tests again).
var roleExecutable = os.Executable

// assistantSocket is where the assistant process reaches the server.
func assistantSocket(dataDir string) string { return filepath.Join(dataDir, "run", "assistant.sock") }

// startAssistantRole listens for the assistant process and keeps one
// running (roles.assistant: process). It is the same binary, started with
// what it needs and nothing else: no master key, no database. A turn that
// finds no process connected runs in the server, so a failure here costs
// isolation, never the assistant.
func (a *App) startAssistantRole(ctx context.Context) error {
	sock := assistantSocket(a.Cfg.DataDir)
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		return err
	}
	os.Remove(sock) // left by a process that did not end cleanly
	l, err := net.Listen("unix", sock)
	if err != nil {
		return err
	}
	if err := os.Chmod(sock, 0o600); err != nil {
		l.Close()
		return err
	}
	as := agent.NewAssistants(a.Log)
	a.Agent.SetAssistants(as)
	go as.Serve(l)
	go func() { <-ctx.Done(); l.Close(); as.Close(); os.Remove(sock) }()

	exe, err := roleExecutable()
	if err != nil {
		return err
	}
	go func() {
		wait := time.Second
		for ctx.Err() == nil {
			started := time.Now()
			err := a.runAssistantProcess(ctx, exe, sock)
			if ctx.Err() != nil {
				return
			}
			if time.Since(started) > time.Minute {
				wait = time.Second
			}
			a.Log.Warn("the assistant process ended; starting it again", "error", err, "in", wait)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, 30*time.Second)
		}
	}()
	return nil
}

func (a *App) runAssistantProcess(ctx context.Context, exe, sock string) error {
	args := []string{"local", "role", "assistant", "--socket", sock}
	for _, v := range a.Cfg.OutboundAllow {
		args = append(args, "--outbound-allow", v)
	}
	if a.Cfg.OutboundAllowPrivate {
		args = append(args, "--outbound-allow-private")
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = roleEnv(os.Environ())
	out, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	cmd.Stdout = nil
	if err := cmd.Start(); err != nil {
		return err
	}
	go logLines(out, func(line string) { a.Log.Info("assistant process: " + line) })
	return cmd.Wait()
}

// roleEnv is the server's environment without its secrets: a role gets
// what it needs over its socket.
func roleEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "CAPIVARAFLOW_") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func logLines(r io.Reader, log func(string)) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			log(line)
		}
	}
}
