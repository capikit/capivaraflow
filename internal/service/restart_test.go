package service

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// fakeMachine plays systemd and a capivaraflow that drains before it stops.
type fakeMachine struct {
	mu       sync.Mutex
	pid      string
	state    string
	status   string // what /health says
	calls    []string
	stopped  []int
	restartE error
	dead     bool // never comes back after the restart
	stuck    bool // the restart changes nothing
	stopE    error
}

func (m *fakeMachine) install(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.status == "" {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"status":"` + m.status + `"}`))
	}))
	t.Cleanup(srv.Close)
	oldCtl, oldStop, oldPoll, oldRun := systemctlOut, stopPID, pollEvery, systemdRun
	t.Cleanup(func() { systemctlOut, stopPID, pollEvery, systemdRun = oldCtl, oldStop, oldPoll, oldRun })
	pollEvery, systemdRun = time.Millisecond, func() bool { return true }
	systemctlOut = func(_ context.Context, args ...string) (string, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.calls = append(m.calls, strings.Join(args, " "))
		switch {
		case args[0] == "show" && args[2] == "MainPID":
			return m.pid, nil
		case args[0] == "show" && args[2] == "ActiveState":
			return m.state, nil
		case args[0] == "restart" && m.stuck:
			return "", nil
		case args[0] == "restart", args[0] == "stop" && args[1] == "--no-block":
			// The server drains: it keeps answering, now as "draining".
			m.state, m.status = "deactivating", "draining"
			if m.dead {
				m.status = ""
			}
			return "", m.restartE
		}
		return "", nil
	}
	stopPID = func(pid int) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.stopped = append(m.stopped, pid)
		if m.stopE != nil {
			return m.stopE
		}
		// The second request ends the wait: a new process answers.
		m.pid, m.state, m.status = "200", "active", "ok"
		return nil
	}
	return srv
}

func TestRestartNow(t *testing.T) {
	oldSystemctl, oldStop := systemctlOut, stopPID
	m := &fakeMachine{pid: "100", state: "active", status: "ok"}
	srv := m.install(t)
	var out bytes.Buffer
	if err := restartNow(context.Background(), srv.URL, srv.URL, false, 5*time.Second, &out); err != nil {
		t.Fatal(err)
	}
	if len(m.stopped) != 1 || m.stopped[0] != 100 {
		t.Fatalf("stopped %v, want the old process (100) once", m.stopped)
	}
	if !strings.Contains(strings.Join(m.calls, "\n"), "restart --no-block capivaraflow.service") {
		t.Errorf("no restart asked: %v", m.calls)
	}
	if !strings.Contains(out.String(), "stopping now") || !strings.Contains(out.String(), "answers at") {
		t.Errorf("output: %s", out.String())
	}

	// Already restarting (an update): no second restart, only the stop.
	m = &fakeMachine{pid: "300", state: "deactivating", status: "draining"}
	srv = m.install(t)
	if err := restartNow(context.Background(), srv.URL, srv.URL, false, 5*time.Second, &out); err != nil {
		t.Fatal(err)
	}
	if len(m.stopped) != 1 || m.stopped[0] != 300 || strings.Contains(strings.Join(m.calls, "\n"), "restart") {
		t.Errorf("stopped %v, calls %v: want only the stop of 300", m.stopped, m.calls)
	}

	// systemctl refuses, or capivaraflow never answers again.
	m = &fakeMachine{pid: "100", state: "active", status: "ok", restartE: context.DeadlineExceeded}
	srv = m.install(t)
	if err := restartNow(context.Background(), srv.URL, srv.URL, false, time.Second, &out); err == nil {
		t.Error("no error when systemctl failed")
	}
	m = &fakeMachine{pid: "0", state: "inactive", dead: true}
	srv = m.install(t)
	if err := restartNow(context.Background(), srv.URL, srv.URL, false, 10*time.Millisecond, &out); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Errorf("err = %v, want: did not answer", err)
	}
	// The old process cannot be stopped; the caller gives up waiting.
	m = &fakeMachine{pid: "100", state: "active", status: "ok", stopE: syscall.EPERM}
	srv = m.install(t)
	if err := restartNow(context.Background(), srv.URL, srv.URL, false, time.Second, &out); err == nil || !strings.Contains(err.Error(), "pid 100") {
		t.Errorf("err = %v, want the stop's", err)
	}
	m = &fakeMachine{pid: "100", state: "active", status: "ok", stuck: true}
	srv = m.install(t)
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer stop()
	if err := restartNow(ctx, srv.URL, srv.URL, false, time.Minute, &out); err == nil {
		t.Error("no error when the caller gave up")
	}
	garbled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("not json")) }))
	defer garbled.Close()
	if HealthStatus(context.Background(), garbled.URL) != "" {
		t.Error("a status from an answer that is not JSON")
	}
	systemdRun = func() bool { return false }
	// The real ones: systemctl may be missing (an error, then); the stop
	// ends a process of the test's own.
	systemctlOut, stopPID = oldSystemctl, oldStop
	if _, err := systemctlOut(context.Background(), "no-such-command"); err == nil || !strings.HasPrefix(err.Error(), "systemctl no-such-command: ") {
		t.Errorf("a command systemctl does not have: %v", err)
	}
	child := exec.Command("sleep", "30")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if err := stopPID(child.Process.Pid); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err == nil {
		t.Error("the child was not stopped")
	}
	if err := (Layout{Prefix: t.TempDir()}).Restart(context.Background(), true, time.Second, &out); err != ErrNoSystemd {
		t.Errorf("err = %v without systemd", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if sleep(ctx, time.Hour) == nil {
		t.Error("sleep ignored a cancelled context")
	}
	if HealthStatus(context.Background(), "http://127.0.0.1:1") != "" || HealthStatus(context.Background(), "::bad") != "" {
		t.Error("a status from nowhere")
	}
}
