package orchestrator

import (
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
	"capivaraflow/internal/imagepull"
)

// Events: what the control loop did to an application, for its event
// history (internal/events). The loop calls these helpers at each step; they
// only record, never change the reconcile's outcome.

// UseEvents makes the orchestrator record its actions as events.
func (o *Orchestrator) UseEvents(r *events.Recorder) { o.events = r }

// eventState is what the event helpers remember about a service, so they
// record transitions (became ready, scaled) rather than every pass.
type eventState struct {
	known   bool // desired seen once (no scale event on the first pass)
	desired int
	rollout string               // hash being rolled out, "" when none
	ready   map[string]time.Time // container id → start of the run seen ready
	unready map[string]time.Time // container id → start of the run seen unready
}

func (o *Orchestrator) obj(st *state) events.Object { return events.ForService(st.svc) }

// noteDesired records scaling and stopping.
func (o *Orchestrator) noteDesired(st *state, desired int) {
	ev := &st.ev
	if !ev.known {
		ev.known, ev.desired = true, desired
		return
	}
	prev := ev.desired
	if prev == desired {
		return
	}
	ev.desired = desired
	switch {
	case desired == 0:
		o.events.Normal(o.obj(st), domain.ReasonStopped, "Stopped: scaled down from %d replicas to 0", prev)
	case desired > prev:
		o.events.Normal(o.obj(st), domain.ReasonScaledUp, "Scaled up from %d to %d replicas", prev, desired)
	default:
		o.events.Normal(o.obj(st), domain.ReasonScaledDown, "Scaled down from %d to %d replicas", prev, desired)
	}
}

// noteCreated records a new replica and, the first time a new version
// replaces old replicas, the start of the rollout.
func (o *Orchestrator) noteCreated(st *state, info container.Info, outdated int, hash string) {
	if outdated > 0 && st.ev.rollout != hash {
		st.ev.rollout = hash
		o.events.Normal(o.obj(st), domain.ReasonRolloutStarted, "Rolling update started: %d old replicas to replace with image %s", outdated, st.svc.Image)
	}
	o.events.Normal(o.obj(st), domain.ReasonStarted, "Started replica %s (image %s)", info.Name, st.svc.Image)
}

// noteRestart records a stopped replica started again; past a few restarts
// in a row it is a back-off.
func (o *Orchestrator) noteRestart(st *state, c container.Info, killed bool, reason string, failures int) {
	switch {
	case failures >= 3:
		o.events.Warning(o.obj(st), domain.ReasonBackOff, "Back-off restarting failed replica %s", c.Name)
	case killed:
		o.events.Warning(o.obj(st), domain.ReasonRestarted, "Restarted replica %s: its %s", c.Name, reason)
	case c.ExitCode != 0:
		o.events.Warning(o.obj(st), domain.ReasonRestarted, "Restarted replica %s (exit code %d)", c.Name, c.ExitCode)
	default:
		o.events.Normal(o.obj(st), domain.ReasonRestarted, "Restarted replica %s (it exited)", c.Name)
	}
}

// noteKilled records a replica stopped because a check failed.
func (o *Orchestrator) noteKilled(st *state, c container.Info, reason string) {
	o.events.Warning(o.obj(st), domain.ReasonUnhealthy, "Replica %s is unhealthy, restarting it: %s", c.Name, reason)
}

// noteError records an error of a reconcile pass, unless already recorded.
func (o *Orchestrator) noteError(st *state, err error) {
	if !imagepull.IsReported(err) {
		o.events.Warning(o.obj(st), domain.ReasonFailed, "%s", err.Error())
	}
}

// noteObserved records replicas that became ready or stopped passing their
// readiness check, and the end of a rollout. Called with the replicas just
// listed and their computed health.
func (o *Orchestrator) noteObserved(st *state, reps []domain.ServiceReplica, desired int) {
	ev := &st.ev
	if ev.ready == nil {
		ev.ready, ev.unready = map[string]time.Time{}, map[string]time.Time{}
	}
	seen := map[string]bool{}
	allCurrent, readyCurrent := true, 0
	for _, r := range reps {
		seen[r.ID] = true
		if !r.Current {
			allCurrent = false
		}
		if r.StartedAt == nil || r.State != "running" {
			continue
		}
		run := *r.StartedAt
		switch {
		case r.Ready:
			if r.Current {
				readyCurrent++
			}
			if !ev.ready[r.ID].Equal(run) {
				ev.ready[r.ID] = run
				o.events.Normal(o.obj(st), domain.ReasonReady, "Replica %s is ready", r.Name)
			}
		case r.Check == "unready":
			// News when a ready replica stops passing, or when a new one
			// still fails past the check's own allowance (a replica that is
			// still booting fails a few tries, which is no news).
			wasReady := ev.ready[r.ID].Equal(run)
			if !wasReady && (ev.unready[r.ID].Equal(run) || time.Since(run) < readinessAllowance(st.svc)) {
				continue
			}
			if msg := o.readinessMessage(st, r.ID); msg != "" {
				ev.unready[r.ID] = run
				delete(ev.ready, r.ID) // ready again later is news
				o.events.Warning(o.obj(st), domain.ReasonUnhealthy, "Replica %s failed its readiness check: %s", r.Name, msg)
			}
		}
	}
	for id := range ev.ready {
		if !seen[id] {
			delete(ev.ready, id)
		}
	}
	for id := range ev.unready {
		if !seen[id] {
			delete(ev.unready, id)
		}
	}
	if ev.rollout != "" && allCurrent && readyCurrent >= desired {
		ev.rollout = ""
		o.events.Normal(o.obj(st), domain.ReasonRolloutDone, "Rolling update done: %d replicas run image %s", readyCurrent, st.svc.Image)
	}
}

// readinessAllowance is how long a new replica may fail its readiness
// check before that is worth an event: its initial delay plus as many
// tries as count as a failure.
func readinessAllowance(svc domain.Service) time.Duration {
	_, p, _ := svc.Probes()
	if p == nil {
		return MinReady
	}
	return time.Duration(p.InitialDelaySec+p.Period()*p.Failures()) * time.Second
}

func (o *Orchestrator) readinessMessage(st *state, id string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if ps := st.probes[id]; ps != nil && ps.lastMsg != "" {
		return ps.lastMsg
	}
	return ""
}
