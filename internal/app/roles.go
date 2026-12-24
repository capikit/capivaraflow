package app

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/config"
	"capivaraflow/internal/engine"
)

// roleExecutable is the program a role runs: this binary. Tests replace it
// (a test binary started again would run the tests again).
var roleExecutable = os.Executable

// roleSocket is where a role's process reaches the server.
func roleSocket(dataDir, role string) string { return filepath.Join(dataDir, "run", role+".sock") }

// roleServer is the server's end of a role's link.
type roleServer interface {
	Serve(net.Listener)
	Close()
}

// startAssistantRole runs the assistant's model loop in a process of its
// own (roles.assistant: process). A turn that finds no process connected
// runs in the server, so a failure here costs isolation, never the assistant.
func (a *App) startAssistantRole(ctx context.Context) error {
	as := agent.NewAssistants(a.Log)
	if err := a.startRole(ctx, "assistant", as); err != nil {
		return err
	}
	a.Agent.SetAssistants(as)
	return nil
}

// startWorkerRole runs the steps that only compute in a process of its own
// (roles.worker: process). Without a process connected they run in the server.
func (a *App) startWorkerRole(ctx context.Context) error {
	ws := engine.NewWorkers(a.Log)
	if err := a.startRole(ctx, "worker", ws); err != nil {
		return err
	}
	a.Engine.SetWorkers(ws)
	return nil
}

// startRole listens for a role's process and keeps one running. It is the
// same binary, started with what it needs and nothing else: no master key,
// no database.
func (a *App) startRole(ctx context.Context, role string, srv roleServer) error {
	sock := roleSocket(a.Cfg.DataDir, role)
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		return err
	}
	os.Remove(sock) // left by a process that did not end cleanly
	exe, err := roleExecutable()
	if err != nil {
		return err
	}
	l, err := net.Listen("unix", sock)
	if err != nil {
		return err
	}
	if err := os.Chmod(sock, 0o600); err != nil {
		l.Close()
		return err
	}
	go srv.Serve(l)
	go func() { <-ctx.Done(); l.Close(); srv.Close(); os.Remove(sock) }()
	go func() {
		wait := time.Second
		for ctx.Err() == nil {
			started := time.Now()
			err := a.runRoleProcess(ctx, exe, role, sock)
			if ctx.Err() != nil {
				return
			}
			if time.Since(started) > time.Minute {
				wait = time.Second
			}
			a.Log.Warn("the "+role+" process ended; starting it again", "error", err, "in", wait)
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

func (a *App) runRoleProcess(ctx context.Context, exe, role, sock string) error {
	args := []string{"local", "role", role, "--socket", sock}
	for _, v := range a.Cfg.OutboundAllow {
		args = append(args, "--outbound-allow", v)
	}
	if a.Cfg.OutboundAllowPrivate {
		args = append(args, "--outbound-allow-private")
	}
	for _, p := range servedPorts(a.Cfg) {
		args = append(args, "--outbound-served", fmt.Sprintf("%d-%d", p.From, p.To))
	}
	if role == "worker" {
		args = append(args, "--memory", strconv.Itoa(a.Cfg.WorkerMemoryMB))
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
	go logLines(out, func(line string) { a.Log.Info(role + " process: " + line) })
	return cmd.Wait()
}

// roleEnv is the server's environment without its settings and secrets
// (CAPIVARAFLOW_* and the providers' own variables the settings read): a
// role gets what it needs over its socket.
func roleEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "CAPIVARAFLOW_") || config.IsEnvSecret(name) {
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
