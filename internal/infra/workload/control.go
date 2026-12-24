package workload

import (
	"capivaraflow/internal/infra/desk"
	"context"
	"errors"
	"fmt"
	"strings"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/signals"
)

// controlCopies pauses, resumes or signals the running copies of a
// container (one of them when which is given). These change no field: a
// pause lasts until resume or until the copy is replaced.
func (m *Desk) controlCopies(ctx context.Context, s domain.Service, action, which, sig string, opt desk.Opts) (any, error) {
	if m.orch == nil {
		return nil, desk.ErrUnavailable
	}
	ctrl, ok := m.orch.Controller()
	if !ok {
		return nil, fmt.Errorf("%w: this engine cannot %s containers", domain.ErrConflict, action)
	}
	if action == "signal" {
		if strings.TrimSpace(sig) == "" {
			return nil, domain.Invalid("signal", "say which signal: SIGHUP, HUP or 1")
		}
		n, err := signals.Parse(sig)
		if err != nil {
			return nil, domain.Invalid("signal", err.Error())
		}
		sig = signals.Name(n)
	}
	var picked []domain.ServiceReplica
	found := false
	for _, r := range m.orch.Status(s).Replicas {
		if which != "" && r.Name != which {
			continue
		}
		found = true
		// A paused copy gets no signal: it would wait until resumed.
		if r.State == "running" || (r.State == container.StatePaused && action != "signal") {
			picked = append(picked, r)
		}
	}
	if len(picked) == 0 {
		if which != "" && !found {
			return nil, fmt.Errorf("%w: container %q has no copy %q", domain.ErrNotFound, s.Name, which)
		}
		if which != "" {
			return nil, fmt.Errorf("%w: copy %q is not running", domain.ErrConflict, which)
		}
		if action == "signal" {
			return nil, fmt.Errorf("%w: container %q has no running copy that is not paused", domain.ErrConflict, s.Name)
		}
		return nil, fmt.Errorf("%w: container %q has no running copy", domain.ErrConflict, s.Name)
	}
	if opt.DryRun {
		return desk.Done(*resource.KindOf("container"), resource.Object{Kind: "container", Name: s.Name}, desk.ActUpdated, nil, opt), nil
	}
	var names []string
	var errs []error
	for _, r := range picked {
		var err error
		switch action {
		case "pause":
			if r.State == container.StatePaused {
				continue
			}
			err = ctrl.Pause(ctx, r.ID)
		case "resume":
			if r.State != container.StatePaused {
				continue
			}
			err = ctrl.Resume(ctx, r.ID)
		default:
			err = ctrl.Signal(ctx, r.ID, sig)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Name, err))
			continue
		}
		names = append(names, r.Name)
	}
	m.orch.Kick()
	if err := errors.Join(errs...); err != nil {
		// Said as it is: no cgroups here, a copy that just ended. The copies
		// it did reach are named too.
		if len(names) > 0 {
			return nil, fmt.Errorf("%w: done for %s; failed: %v", domain.ErrConflict, strings.Join(names, ", "), err)
		}
		return nil, fmt.Errorf("%w: %v", domain.ErrConflict, err)
	}
	verb := map[string]string{"pause": "paused", "resume": "resumed", "signal": "got " + sig}[action]
	if len(names) == 0 {
		return map[string]any{"message": fmt.Sprintf("nothing to do: the copies of container %q are already %s", s.Name, verb)}, nil
	}
	return map[string]any{"message": fmt.Sprintf("%s: %s", verb, strings.Join(names, ", "))}, nil
}
