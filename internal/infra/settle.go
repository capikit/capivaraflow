package infra

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/orchestrator"
)

// Refused is a version of a container that was given up on: why, and the
// version brought back in its place.
type Refused struct {
	Version int  `json:"version"`
	Reason  Said `json:"reason"`
	// Lines are the last ones it wrote, while the server remembers them.
	Lines []string `json:"lines,omitempty"`
	// Back is the version that runs in its place, and Now the number it has
	// since then; 0 when none was brought back.
	Back int `json:"back,omitempty"`
	Now  int `json:"now,omitempty"`
}

// refusal reads why a version was given up on, as the orchestrator records
// it (rollout.go); what went wrong last is in the end, when it is known.
var refusal = regexp.MustCompile(`^version \d+: (its copies kept crashing \(\d+ restarts\)|no copy became ready within ([^\s:]+))(?:: (.+)| \((.+)\))?$`)

// refusedIn is the version a container's rollout gave up on, nil for none.
func refusedIn(ro *domain.RolloutStatus) *Refused {
	if ro == nil || (ro.State != domain.RolloutFailed && ro.State != domain.RolloutRolledBack) {
		return nil
	}
	r := &Refused{Version: ro.Refused, Lines: ro.Lines}
	if ro.RestoredFrom != 0 {
		r.Back, r.Now = ro.RestoredFrom, ro.Revision
	}
	r.Reason = say("reason.other", "text", ro.Reason)
	if m := refusal.FindStringSubmatch(ro.Reason); m != nil {
		problem := m[3] + m[4]
		code := exitCode.FindStringSubmatch(problem)
		switch {
		case code != nil && len(r.Lines) == 0: // whatever it wrote is gone
			r.Reason = say("reason.ended.once", "code", code[1])
		case problem != "":
			r.Reason = *seen(problem, 0, r.Lines)
		case m[2] != "":
			r.Reason = say("reason.late", "time", m[2])
		default:
			r.Reason = say("reason.other", "text", m[1])
		}
	}
	return r
}

// err says it to whoever waited for the version.
func (r *Refused) err(name string) error {
	text := fmt.Sprintf("container %q: version %d was refused: %s", name, r.Version, r.Reason.Text)
	if r.Back != 0 {
		text += fmt.Sprintf(" (version %d is back in its place)", r.Back)
	}
	return withLines(text, r.Lines)
}

func withLines(text string, lines []string) error {
	if len(lines) > 0 {
		text += "\n" + strings.Join(lines, "\n")
	}
	return errors.New(text)
}

// settleEvery is how often Settle looks.
const settleEvery = 500 * time.Millisecond

// Settle waits until a container that was just restarted, turned on or
// rolled back settles: its version works in all its copies, or it is off,
// asleep or done. One that is refused, or does not work, is an error that
// says why.
func (m *Manager) Settle(ctx context.Context, ws, name string) (resource.Object, error) {
	began := time.Now()
	var first domain.ServiceStatus
	since := 0 // a version refused before this one is old news
	for look := 0; ; look++ {
		o, err := m.Get(ctx, ws, "container", name)
		if err != nil {
			return o, err
		}
		st, _ := o.Status.Details.(domain.ServiceStatus)
		ro := domain.RolloutStatus{}
		if st.Rollout != nil {
			ro = *st.Rollout
		}
		if look == 0 {
			first, since = st, ro.Revision
			if ro.State == domain.RolloutFailed {
				since++
			}
		}
		if ro.Refused != 0 && ro.Refused >= since {
			return o, refusedIn(&ro).err(name)
		}
		switch {
		case o.Status.State == resource.StateReady, o.Status.State == resource.StateStopped, o.Status.State == resource.StateIdle:
			return o, nil
		case o.Status.Reason == "Ended", o.Status.Reason == "PortClosed":
			return o, fmt.Errorf("container %q: %s", name, o.Status.Message)
		case ro.State != domain.RolloutProgressing && (st.Restarts-first.Restarts >= orchestrator.CrashLoopRestarts || time.Since(began) > deadline(o)):
			// A version that worked before is given up on by nobody else.
			return o, m.broken(ctx, ws, name)
		}
		select {
		case <-ctx.Done():
			return o, fmt.Errorf("container %q did not get ready in the time there was: %s %s", name, o.Status.Summary, o.Status.Message)
		case <-time.After(settleEvery):
		}
	}
}

// deadline is how long a container's version may take to get ready.
func deadline(o resource.Object) time.Duration {
	var cs resource.ContainerSpec
	_ = resource.DecodeSpec(o, &cs)
	return domain.RolloutPolicy{ProgressDeadlineSec: cs.ProgressDeadlineSec}.Deadline()
}

// broken says why a container does not work, as an error.
func (m *Manager) broken(ctx context.Context, ws, name string) error {
	text := fmt.Sprintf("container %q does not work", name)
	w, err := m.Why(ctx, ws, "container", name)
	if err != nil {
		return errors.New(text)
	}
	for _, s := range []*Said{w.Reason, w.Cause} {
		if s != nil {
			text += ": " + s.Text
		}
	}
	return withLines(text, w.Lines)
}
