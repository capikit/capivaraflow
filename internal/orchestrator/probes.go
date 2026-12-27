package orchestrator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

// Health checks, the way the kubelet's prober runs them: each replica gets
// one worker per check, started when the replica starts and stopped when it
// stops. A worker waits InitialDelaySec from the start, then checks every
// PeriodSec. The startup check runs first and gates the others; once it
// passes it never runs again. Readiness decides whether the replica takes
// traffic; liveness and an exhausted startup check get the replica killed
// with its grace period and started again by the control loop (with the
// same backoff as a crash).

// probeState is what the checks say about one run of a replica.
type probeState struct {
	startedAt time.Time // the container run the workers watch
	key       string    // the checks' config; a change restarts the workers
	cancel    context.CancelFunc
	started   bool   // the startup check passed (or there is none)
	ready     bool   // the readiness check passes (or there is none)
	failed    string // why the replica must be restarted
	lastMsg   string // the latest readiness failure, for the status
	killing   bool
}

func probeKey(svc domain.Service) string {
	s, r, l := svc.Probes()
	b, _ := json.Marshal([]*domain.Probe{s, r, l})
	return string(b)
}

// syncProbes starts workers for running replicas that have none (or whose
// run or checks changed) and stops those of replicas that stopped.
func (o *Orchestrator) syncProbes(ctx context.Context, st *state, list []container.Info) {
	key := probeKey(st.svc)
	o.mu.Lock()
	defer o.mu.Unlock()
	seen := map[string]bool{}
	for _, c := range list {
		if !c.Running() || c.StartedAt == nil {
			continue
		}
		seen[c.ID] = true
		ps := st.probes[c.ID]
		if ps != nil && ps.startedAt.Equal(*c.StartedAt) && ps.key == key {
			continue
		}
		if ps != nil {
			ps.cancel()
		}
		pctx, cancel := context.WithCancel(ctx)
		ps = &probeState{startedAt: *c.StartedAt, key: key, cancel: cancel}
		st.probes[c.ID] = ps
		o.watch(pctx, st.svc, c.ID, ps)
	}
	for id, ps := range st.probes {
		if !seen[id] {
			ps.cancel()
			delete(st.probes, id)
		}
	}
}

// watch starts the workers of one replica run. Called with o.mu held.
func (o *Orchestrator) watch(ctx context.Context, svc domain.Service, id string, ps *probeState) {
	startup, readiness, liveness := svc.Probes()
	gate := make(chan struct{})
	if startup == nil {
		ps.started = true
		close(gate)
	} else {
		go o.probe(ctx, svc, id, ps.startedAt, startup, nil, func(ok bool, fails int, msg string) bool {
			o.mu.Lock()
			defer o.mu.Unlock()
			switch {
			case ok:
				ps.started = true
				close(gate)
			case fails >= startup.Failures():
				ps.failed = fmt.Sprintf("startup check failed %d times (%s)", fails, msg)
			default:
				return false
			}
			o.Kick()
			return true
		})
	}
	if readiness == nil {
		ps.ready = true
	} else {
		go o.probe(ctx, svc, id, ps.startedAt, readiness, gate, func(ok bool, fails int, msg string) bool {
			o.mu.Lock()
			defer o.mu.Unlock()
			was := ps.ready
			switch {
			case ok:
				ps.ready, ps.lastMsg = true, ""
			case fails >= readiness.Failures() || !ps.ready:
				ps.ready, ps.lastMsg = false, msg
			}
			if ps.ready != was {
				o.Kick()
			}
			return false
		})
	}
	if liveness != nil {
		go o.probe(ctx, svc, id, ps.startedAt, liveness, gate, func(ok bool, fails int, msg string) bool {
			if ok || fails < liveness.Failures() {
				return false
			}
			o.mu.Lock()
			ps.failed = fmt.Sprintf("liveness check failed %d times (%s)", fails, msg)
			o.mu.Unlock()
			o.Kick()
			return true
		})
	}
}

// probe runs one check until report returns true or ctx ends. fails counts
// the failures in a row.
func (o *Orchestrator) probe(ctx context.Context, svc domain.Service, id string, startedAt time.Time, p *domain.Probe,
	gate <-chan struct{}, report func(ok bool, fails int, msg string) bool) {
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return
		}
	}
	if !sleep(ctx, time.Until(startedAt.Add(time.Duration(p.InitialDelaySec)*time.Second))) {
		return
	}
	fails := 0
	held, _ := o.eng.(interface {
		HeldSince(id string, t time.Time) bool
	})
	for {
		began := time.Now()
		msg := o.check(ctx, svc, id, p)
		if ctx.Err() != nil {
			return
		}
		if msg != "" && held != nil && held.HeldSince(id, began) {
			// It stood still while a backup copied its volume: the check
			// is made again, and this one says nothing.
			if !sleep(ctx, time.Second) {
				return
			}
			continue
		}
		if msg == "" {
			fails = 0
		} else {
			fails++
		}
		if report(msg == "", fails, msg) {
			return
		}
		if !sleep(ctx, time.Duration(p.Period())*time.Second) {
			return
		}
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// check runs a check once; it returns why it failed, or "" when it passed.
func (o *Orchestrator) check(ctx context.Context, svc domain.Service, id string, p *domain.Probe) string {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(p.Timeout())*time.Second)
	defer cancel()
	switch p.Type {
	case "exec":
		ex, ok := o.eng.(container.Execer)
		if !ok {
			return "this container engine cannot run commands in containers"
		}
		var out lockedBuffer // stdout and stderr are copied concurrently
		code, err := ex.Exec(ctx, id, container.ExecSpec{Cmd: p.Command, Stdout: &out, Stderr: &out})
		switch {
		case ctx.Err() != nil:
			return fmt.Sprintf("the command took longer than %ds", p.Timeout())
		case err != nil:
			return err.Error()
		case code != 0:
			msg := fmt.Sprintf("the command exited with code %d", code)
			if s := strings.TrimSpace(out.String()); s != "" {
				msg += ": " + truncate(s, 200)
			}
			return msg
		}
		return ""
	case "http":
		client := &http.Client{Transport: &http.Transport{
			DialContext:       func(ctx context.Context, _, _ string) (net.Conn, error) { return o.eng.Dial(ctx, id, p.Port) },
			DisableKeepAlives: true,
		}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+svc.Name+p.Path, nil)
		if err != nil {
			return err.Error()
		}
		req.Header.Set("User-Agent", "capivaraflow-health")
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Sprintf("GET %s on port %d: %v", p.Path, p.Port, err)
		}
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 400 {
			return fmt.Sprintf("GET %s on port %d answered %d", p.Path, p.Port, resp.StatusCode)
		}
		return ""
	default: // tcp
		conn, err := o.eng.Dial(ctx, id, p.Port)
		if err != nil {
			return fmt.Sprintf("port %d does not accept connections", p.Port)
		}
		conn.Close()
		return ""
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.b.Len() > 4096 {
		return len(p), nil // enough for the message
	}
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// replicaHealth reports whether a replica can take traffic (running for
// MinReady, started and passing its readiness check) and what its checks
// say, for the status.
func (o *Orchestrator) replicaHealth(st *state, c container.Info) (ready bool, check string) {
	if !c.Running() || c.StartedAt == nil {
		return false, ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	ps := st.probes[c.ID]
	switch {
	case ps == nil || !ps.startedAt.Equal(*c.StartedAt):
		return false, "starting"
	case ps.failed != "":
		return false, "unhealthy"
	case !ps.started:
		return false, "starting"
	case !ps.ready:
		return false, "unready"
	case time.Since(*c.StartedAt) < MinReady:
		return false, "starting"
	}
	return true, ""
}

// killUnhealthy stops the replicas whose liveness or startup check failed;
// the restart loop then starts them again. The stop runs in the background
// because it may wait out the replica's grace period.
func (o *Orchestrator) killUnhealthy(st *state, ctrs []container.Info) {
	svc := st.svc
	for _, c := range ctrs {
		if !c.Running() {
			continue
		}
		o.mu.Lock()
		ps := st.probes[c.ID]
		if ps == nil || ps.failed == "" || ps.killing {
			o.mu.Unlock()
			continue
		}
		ps.killing = true
		reason := ps.failed
		st.killed[c.ID] = reason
		for i := range st.replicas {
			if st.replicas[i].ID == c.ID {
				st.replicas[i].Ready = false // the others answer from now on
			}
		}
		o.mu.Unlock()
		if o.leaving != nil {
			o.leaving(svc.WorkspaceID)
		}
		o.log.Info("orchestrator: restarting unhealthy replica", "service", svc.Name, "replica", c.Name, "reason", reason)
		o.audit(svc, "infra.service.replica.unhealthy", c.Name, map[string]any{"reason": reason})
		o.noteKilled(st, c, reason)
		grace := time.Duration(svc.StopTimeoutSec) * time.Second
		if grace <= 0 {
			grace = container.DefaultStopTimeout
		}
		go func(id string) {
			ctx, cancel := context.WithTimeout(context.Background(), grace+30*time.Second)
			defer cancel()
			_ = o.eng.Stop(ctx, id, -1)
			o.Kick()
		}(c.ID)
	}
}
