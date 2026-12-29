package orchestrator

// Rollout tracking and automatic rollback, after Kubernetes' Deployment
// controller: a revision's rollout progresses while new replicas become
// ready; it fails when none does for the progress deadline
// (progressDeadlineSeconds) or when its replicas keep crashing. Kubernetes
// only reports the failure; capivaraflow then also goes back to the newest
// revision that completed (unless autoRollback is off), which stops the
// rollout: the old replicas match the restored definition again and the
// failed new ones are retired as outdated.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

// CrashLoopRestarts is how many restarts of a revision's replicas during
// its rollout count as a crash loop that fails it.
var CrashLoopRestarts = 3

// RevisionStore is what rollout tracking needs from persistence; a store
// without it disables tracking and automatic rollback.
type RevisionStore interface {
	ServiceRevision(ctx context.Context, serviceID string, number int) (domain.ServiceRevision, error)
	ServiceRevisions(ctx context.Context, serviceID string) ([]domain.ServiceRevision, error)
	SetRevisionState(ctx context.Context, serviceID string, number int, state, reason string) error
	SetRevisionImage(ctx context.Context, serviceID string, number int, imageID string) error
}

// rollout is what the orchestrator knows of the current revision's rollout.
type rollout struct {
	revision     int
	state        string
	reason       string
	source       string
	restoredFrom int
	progressAt   time.Time // the last time a new replica became ready
	bestReady    int
	restarts0    int // the service's restart count when the rollout started
	refused      int // of an automatic rollback: the revision given up on
	// deciding: given up on a moment ago, while the version before is
	// brought back. Nobody hears of the refusal before it is known whether
	// one was.
	deciding bool
}

// lastWords are the last lines a copy of a refused revision wrote.
type lastWords struct {
	revision int
	lines    []string
}

// checkRollout follows the current revision's rollout of st and fails it,
// rolling back when the policy says so. observed is false when the pass
// ended early, so st.replicas may predate the revision: only the deadline
// and the crash count are checked then.
func (o *Orchestrator) checkRollout(ctx context.Context, st *state, observed bool) {
	rs, ok := o.store.(RevisionStore)
	if !ok {
		return
	}
	o.mu.Lock()
	svc := st.svc
	if svc.Revision == 0 {
		o.mu.Unlock()
		return
	}
	ro := &st.rollout
	if ro.revision != svc.Revision {
		restarts := st.restarts
		// A revision still rolling out when a newer one came never
		// finishes: it says so instead of "progressing" forever.
		prev, prevState := ro.revision, ro.state
		o.mu.Unlock()
		if prev != 0 && prevState == domain.RolloutProgressing {
			if err := rs.SetRevisionState(ctx, svc.ID, prev, domain.RolloutReplaced, ""); err != nil {
				o.log.Warn("orchestrator: revision state", "service", svc.Name, "error", err)
			}
		}
		rev, err := rs.ServiceRevision(ctx, svc.ID, svc.Revision)
		refused := 0
		if rev.Source == domain.RevisionAutoRollback {
			bad, _ := lastIn(ctx, rs, svc.ID, svc.Revision, domain.RolloutFailed)
			refused = bad.Number
		}
		o.mu.Lock()
		*ro = rollout{revision: svc.Revision, state: domain.RolloutProgressing, progressAt: time.Now(), restarts0: restarts, refused: refused}
		if err == nil {
			ro.source, ro.restoredFrom, ro.reason = rev.Source, rev.RestoredFrom, rev.Reason
			if rev.State != "" {
				ro.state = rev.State
			}
		}
	}
	desired := svc.Replicas
	if svc.Stopped {
		desired = 0
	}
	ready, outdated, paused := 0, 0, 0
	for _, r := range st.replicas {
		switch {
		case !r.Current:
			outdated++
		case r.Ready:
			ready++
		}
		if r.Current && r.State == container.StatePaused {
			paused++
		}
	}
	crashes := st.restarts - ro.restarts0
	lastError := st.lastError
	var save, failed bool
	switch {
	case desired == 0:
		ro.progressAt = time.Now() // nothing to roll out; the deadline waits
	case ro.state == domain.RolloutComplete:
	case observed && ready >= desired && outdated == 0:
		ro.state, save = domain.RolloutComplete, true
	case ro.state == domain.RolloutFailed:
		// Failed already: stays so until its replicas are ready.
	case paused > 0:
		// Someone paused it: the deadline waits until it is resumed, so
		// a pause does not fail the rollout or roll it back.
		ro.progressAt = time.Now()
	case observed && ready > ro.bestReady:
		ro.bestReady, ro.progressAt = ready, time.Now()
	case crashes >= CrashLoopRestarts:
		ro.state, failed = domain.RolloutFailed, true
		ro.reason = fmt.Sprintf("version %d: its copies kept crashing (%d restarts)", ro.revision, crashes)
	case time.Since(ro.progressAt) > svc.Deadline():
		ro.state, failed = domain.RolloutFailed, true
		ro.reason = fmt.Sprintf("version %d: no copy became ready within %s", ro.revision, svc.Deadline())
	}
	if failed && lastError != "" {
		ro.reason += ": " + strings.TrimSuffix(lastError, "; see the logs")
	}
	ro.deciding = failed && svc.RollsBack()
	number, state, reason := ro.revision, ro.state, ro.reason
	copies := slices.Clone(st.replicas)
	o.mu.Unlock()
	if failed { // now: its copies are about to go
		defer func() {
			o.mu.Lock()
			ro.deciding = false
			o.mu.Unlock()
		}()
		lines := o.lastLines(ctx, copies)
		o.mu.Lock()
		st.words = lastWords{number, lines}
		o.mu.Unlock()
	}
	if save {
		if err := rs.SetRevisionState(ctx, svc.ID, number, state, ""); err != nil {
			o.log.Warn("orchestrator: revision state", "service", svc.Name, "error", err)
		}
	}
	if !failed {
		return
	}
	_ = rs.SetRevisionState(ctx, svc.ID, number, state, reason)
	o.audit(svc, "infra.service.rollout.failed", svc.Name, map[string]any{"revision": number, "reason": reason})
	if !svc.RollsBack() {
		return
	}
	to, ok := lastIn(ctx, rs, svc.ID, number, domain.RolloutComplete)
	if !ok {
		o.log.Warn("orchestrator: rollout failed and no earlier revision completed", "service", svc.Name, "revision", number)
		return
	}
	next := svc.FromRevision(to.Spec)
	actx := domain.WithRevisionInfo(ctx, domain.RevisionInfo{Source: domain.RevisionAutoRollback, Actor: domain.ActorSystem,
		RestoredFrom: to.Number, Reason: reason, ImageID: to.ImageID})
	saved, _, err := o.Apply(actx, next)
	if err != nil {
		o.log.Warn("orchestrator: automatic rollback", "service", svc.Name, "error", err)
		return
	}
	o.audit(svc, "infra.service.rollout.rolled-back", svc.Name, map[string]any{"from": number, "to": to.Number,
		"revision": saved.Revision, "reason": reason})
}

// lastIn is the newest revision before number whose rollout ended in state.
func lastIn(ctx context.Context, rs RevisionStore, serviceID string, number int, state string) (domain.ServiceRevision, bool) {
	list, err := rs.ServiceRevisions(ctx, serviceID)
	if err != nil {
		return domain.ServiceRevision{}, false
	}
	for _, r := range list { // newest first
		if r.Number < number && r.State == state {
			return r, true
		}
	}
	return domain.ServiceRevision{}, false
}

// lastLines are the last ones a copy of the current revision that is not
// ready wrote.
func (o *Orchestrator) lastLines(ctx context.Context, copies []domain.ServiceReplica) []string {
	for _, c := range copies {
		if !c.Current || c.Ready {
			continue
		}
		written, _ := o.eng.Logs(ctx, c.ID, 20)
		var out []string
		for _, l := range written {
			if text := []rune(strings.TrimRight(l.Text, " \t\r\n")); len(text) > 0 {
				out = append(out, string(text[:min(len(text), 300)]))
			}
		}
		out = once(out)
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// once leaves out what a program that keeps ending wrote the times before:
// the same lines over and over.
func once(lines []string) []string {
	for n := 1; n < len(lines); n++ {
		if slices.Equal(lines[n:], lines[:len(lines)-n]) {
			return lines[len(lines)-n:]
		}
	}
	return lines
}

// rolloutStatus reports the current revision's rollout; the caller holds o.mu.
func rolloutStatus(st *state, svc domain.Service) *domain.RolloutStatus {
	ro := st.rollout
	if svc.Revision == 0 {
		return nil
	}
	if ro.revision != svc.Revision || ro.deciding { // saved, not yet seen by a pass
		return &domain.RolloutStatus{Revision: svc.Revision, State: domain.RolloutProgressing}
	}
	out := &domain.RolloutStatus{Revision: ro.revision, State: ro.state, Reason: ro.reason}
	if ro.state == domain.RolloutFailed {
		out.Refused = ro.revision
	} else if ro.source == domain.RevisionAutoRollback {
		out.State, out.RestoredFrom, out.Refused = domain.RolloutRolledBack, ro.restoredFrom, ro.refused
	}
	if out.Refused != 0 && out.Refused == st.words.revision {
		out.Lines = st.words.lines
	}
	return out
}
