package orchestrator

import (
	"context"
	"net"
	"sync"
	"time"

	"capivaraflow/internal/domain"
)

// Sleeping when idle (a deployment's sleepAfterMin). An application nobody
// has reached for that long is scaled to no copies, and the next connection
// that comes for it through capivaraflow (a route, a step, a published
// port, a port-forward) wakes it: the copies are made again and the
// connection waits for one to be ready. What it frees is memory and CPU;
// what it costs is the first answer after a quiet time, which takes as
// long as the application takes to start.
//
// Only connections that pass through here count: containers that talk to
// each other directly are not seen, so a database other containers use
// should not sleep.

// wakeWait is how long a connection waits for a sleeping application;
// SleepUnit is what sleepAfterMin counts in (tests shorten it, like MinReady).
var (
	wakeWait = 90 * time.Second
	// wakeDialWait is how long a connection to a deployment that sleeps
	// keeps trying while its copy does not take connections yet.
	wakeDialWait = 10 * time.Second
	SleepUnit    = time.Minute
)

// sleepState is the part of a service's state that sleeping keeps; the
// orchestrator's mutex guards it.
type sleepState struct {
	asleep   bool
	conns    int       // open connections that came through dialReplica
	lastUsed time.Time // when the last one was opened or closed
}

// sleeps decides, on each pass of the control loop, whether the service is
// asleep. An update in progress, a stop by hand and open connections keep
// it as it is.
func (o *Orchestrator) sleeps(st *state, now time.Time) bool {
	svc := st.svc
	o.mu.Lock()
	s := &st.sleep
	if svc.SleepAfterMin <= 0 || svc.Stopped || svc.Replicas == 0 {
		s.asleep = false
		o.mu.Unlock()
		return false
	}
	ready := false
	for _, r := range st.replicas {
		ready = ready || r.Ready
	}
	if s.lastUsed.IsZero() || (!s.asleep && !ready) {
		// The quiet time counts from when it could answer: a server that
		// just started, a copy still starting or an update under way do
		// not put it to sleep.
		s.lastUsed = now
	}
	fell := !s.asleep && s.conns == 0 && now.Sub(s.lastUsed) >= time.Duration(svc.SleepAfterMin)*SleepUnit
	if fell {
		s.asleep = true
	}
	asleep := s.asleep
	o.mu.Unlock()
	if fell {
		o.events.Normal(o.obj(st), domain.ReasonAsleep, "Asleep: nobody reached it for %d min; the next connection wakes it", svc.SleepAfterMin)
	}
	return asleep
}

// used notes a connection for the service and wakes it when it sleeps.
func (o *Orchestrator) used(st *state) (woke bool) {
	o.mu.Lock()
	s := &st.sleep
	s.conns++
	s.lastUsed = time.Now()
	woke = s.asleep
	s.asleep = false
	// One stopped by hand is not waited for: nothing will start it.
	sleeper := st.svc.SleepAfterMin > 0 && !st.svc.Stopped && st.svc.Replicas > 0
	o.mu.Unlock()
	if woke {
		o.events.Normal(o.obj(st), domain.ReasonWoken, "Woken by a connection")
		o.Kick()
	}
	return woke || sleeper
}

func (o *Orchestrator) released(st *state) {
	o.mu.Lock()
	st.sleep.conns--
	st.sleep.lastUsed = time.Now()
	o.mu.Unlock()
}

// awaitReplica waits for a replica that can answer, for a service that may
// have been asleep. It gives up with ctx or after wakeWait.
func (o *Orchestrator) awaitReplica(ctx context.Context, st *state) {
	deadline := time.Now().Add(wakeWait)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		o.mu.Lock()
		ready := false
		for _, r := range st.replicas {
			ready = ready || r.Ready
		}
		o.mu.Unlock()
		if ready {
			return
		}
		o.Kick()
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// countedConn tells the orchestrator when a connection it handed out ends.
type countedConn struct {
	net.Conn
	once sync.Once
	done func()
}

func (c *countedConn) Close() error {
	c.once.Do(c.done)
	return c.Conn.Close()
}

// CloseWrite keeps half-closing working through the wrapper (pipe uses it).
func (c *countedConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}
