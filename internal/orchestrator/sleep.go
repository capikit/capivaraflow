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
	asleep bool
	// waking: a connection woke it and its copy is not answering yet, so
	// the connections that come meanwhile wait instead of failing.
	waking   bool
	wokeAt   time.Time
	readyAt  time.Time // when the woken copy was first seen ready
	conns    int       // open connections that came through dialReplica
	lastUsed time.Time // when the last one was opened or closed
}

// sleeps decides, on each pass of the control loop, whether the service is
// asleep. An update in progress, a stop by hand and open connections keep
// it as it is. running is how many containers it has now.
func (o *Orchestrator) sleeps(st *state, now time.Time, running int) bool {
	svc := st.svc
	o.mu.Lock()
	s := &st.sleep
	if svc.SleepAfterMin <= 0 || svc.Stopped || svc.Replicas == 0 {
		s.asleep, s.waking = false, false
		o.mu.Unlock()
		return false
	}
	ready := false
	for _, r := range st.replicas {
		ready = ready || r.Ready
	}
	if s.lastUsed.IsZero() && running == 0 && !svc.UpdatedAt.IsZero() && svc.UpdatedAt.Before(o.started) {
		// From before the server started and with no container: it was
		// asleep (the state is only in memory). It stays so, instead of
		// every sleeper starting at once after each restart.
		s.asleep, s.lastUsed = true, now
	}
	if s.lastUsed.IsZero() || (!s.asleep && !ready) {
		// The quiet time counts from when it could answer: a server that
		// just started, a copy still starting or an update under way do
		// not put it to sleep.
		s.lastUsed = now
	}
	if s.waking {
		switch {
		case ready && s.readyAt.IsZero():
			s.readyAt = now
		case ready && now.Sub(s.readyAt) >= wakeDialWait, now.Sub(s.wokeAt) >= wakeWait+wakeDialWait:
			s.waking = false // it answers, or it never came up: nothing to wait for
		}
	}
	fell := !s.asleep && s.conns == 0 && now.Sub(s.lastUsed) >= time.Duration(svc.SleepAfterMin)*SleepUnit
	if fell {
		s.asleep, s.waking = true, false
		// Its copies are about to be stopped: a connection that comes while
		// they stop must wait for a new one, not be handed a dying one.
		for i := range st.replicas {
			st.replicas[i].Ready, st.replicas[i].State = false, "stopping"
		}
	}
	asleep := s.asleep
	o.mu.Unlock()
	if fell {
		o.events.Normal(o.obj(st), domain.ReasonAsleep, "Asleep: nobody reached it for %d min; the next connection wakes it", svc.SleepAfterMin)
	}
	return asleep
}

// used notes a connection for the service and wakes it when it sleeps. It
// reports whether the connection should wait for a copy: only while one
// is being woken, so a deployment that is simply broken answers at once.
func (o *Orchestrator) used(st *state) (wait bool) {
	o.mu.Lock()
	s := &st.sleep
	now := time.Now()
	s.conns++
	s.lastUsed = now
	woke := s.asleep
	if woke {
		s.asleep, s.waking, s.wokeAt, s.readyAt = false, true, now, time.Time{}
	}
	wait = s.waking
	o.mu.Unlock()
	if woke {
		o.events.Normal(o.obj(st), domain.ReasonWoken, "Woken by a connection")
		o.Kick()
	}
	return wait
}

func (o *Orchestrator) released(st *state) {
	o.mu.Lock()
	st.sleep.conns--
	st.sleep.lastUsed = time.Now()
	o.mu.Unlock()
}

// awaitReplica waits for a replica that can answer, for a service being
// woken. It gives up with ctx, after wakeWait, or when the wake is over.
func (o *Orchestrator) awaitReplica(ctx context.Context, st *state) {
	deadline := time.Now().Add(wakeWait)
	for i := 0; time.Now().Before(deadline) && ctx.Err() == nil; i++ {
		o.mu.Lock()
		ready, waking := false, st.sleep.waking
		for _, r := range st.replicas {
			ready = ready || r.Ready
		}
		o.mu.Unlock()
		if ready || !waking {
			return
		}
		if i%5 == 0 {
			o.Kick() // the loop notices a ready copy sooner; not on every look
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// WakeTimeout bounds a connection to a service from outside (a published
// port, a tcp route, a check): long enough for a sleeping one to start. A
// service that is not being woken is answered within dialWait.
const WakeTimeout = 2 * time.Minute

const dialWait = 10 * time.Second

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
