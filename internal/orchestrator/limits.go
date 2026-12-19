package orchestrator

import (
	"context"

	"capivaraflow/internal/container"
)

// syncLimits gives running copies new memory and CPU limits without
// replacing them, as Docker's update and Kubernetes' in-place resize do.
// An engine that cannot (no cgroups here) leaves them as they were made.
func (o *Orchestrator) syncLimits(ctx context.Context, st *state, current []container.Info) {
	ctrl, ok := o.eng.(container.Controller)
	if !ok {
		return
	}
	want := st.svc.LimitsKey()
	for _, c := range current {
		if !c.Running() && c.State != container.StatePaused {
			continue
		}
		o.mu.Lock()
		if o.limits == nil {
			o.limits = map[string]string{}
		}
		have, set := o.limits[c.ID]
		o.mu.Unlock()
		if !set {
			have = c.Labels[container.LabelLimits]
		}
		if have == want {
			continue
		}
		err := ctrl.SetLimits(ctx, c.ID, st.svc.MemoryMB, st.svc.CPUs)
		o.mu.Lock()
		o.limits[c.ID] = want // tried: not again every pass
		o.mu.Unlock()
		if err != nil {
			o.log.Debug("limits not changed on a running copy", "container", c.Name, "error", err)
			continue
		}
		o.audit(st.svc, "infra.service.replica.limits", c.Name, map[string]any{"memoryMb": st.svc.MemoryMB, "cpus": st.svc.CPUs})
	}
}

// Controller is the engine's control of running containers, when it has one.
func (o *Orchestrator) Controller() (container.Controller, bool) {
	c, ok := o.eng.(container.Controller)
	return c, ok
}
