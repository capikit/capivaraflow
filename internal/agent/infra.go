package agent

import (
	"context"
	"errors"
	"fmt"

	"llmflow/internal/domain"
	"llmflow/internal/infra"
	"llmflow/internal/manifest"
)

// Infra is what the assistant uses to see and change applications, routes
// and jobs (infra.Manager).
type Infra interface {
	Inventory(ctx context.Context, ws string) ([]infra.Item, error)
	Export(ctx context.Context, ws, kind, name string) ([]byte, error)
	Apply(ctx context.Context, ws, userID string, data []byte, dryRun bool) (infra.Result, error)
	RunJob(ctx context.Context, ws, name string) (domain.JobRun, error)
	Runs(ctx context.Context, ws, name string, limit int) ([]domain.JobRun, error)
}

// SetInfra gives the assistant the infrastructure tools.
func (a *Agent) SetInfra(i Infra) { a.infra = i }

func (r *run) infraOrErr() (Infra, error) {
	if r.a.infra == nil {
		return nil, errors.New("infrastructure is not available on this server")
	}
	return r.a.infra, nil
}

func (r *run) listInfra(map[string]any) (any, error) {
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	items, err := i.Inventory(r.ctx, r.wsID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"resources": items}, nil
}

func (r *run) getInfra(in map[string]any) (any, error) {
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	data, err := i.Export(r.ctx, r.wsID, s(in, "kind"), s(in, "name"))
	if err != nil {
		return nil, err
	}
	return map[string]any{"yaml": string(data)}, nil
}

// approveInfra asks the user before a change to running infrastructure,
// unless the conversation is in auto mode.
func (r *run) approveInfra(summary, yaml string) error {
	if r.opts.Mode == domain.AgentAuto {
		return nil
	}
	ans, err := r.ask("infra", map[string]any{"summary": summary, "yaml": yaml})
	if err != nil {
		return err
	}
	if !ans.Approved {
		msg := "The user did not allow this change."
		if ans.Message != "" {
			msg += " Their feedback: " + ans.Message
		}
		return errors.New(msg)
	}
	return nil
}

func (r *run) applyInfra(in map[string]any) (any, error) {
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	data := []byte(s(in, "yaml"))
	if kind, err := manifest.Kind(data); err != nil {
		return nil, err
	} else if kind != "application" && kind != "route" && kind != "job" {
		return nil, fmt.Errorf("apply_infra takes application, route or job files, not %s", kind)
	}
	check, err := i.Apply(r.ctx, r.wsID, r.user.ID, data, true)
	if err != nil {
		return nil, err
	}
	if check.Action == "unchanged" {
		return check, nil
	}
	if err := r.approveInfra(check.Message, string(data)); err != nil {
		return nil, err
	}
	res, err := i.Apply(r.ctx, r.wsID, r.user.ID, data, false)
	if err != nil {
		return nil, err
	}
	_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
		Action: "infra." + res.Kind + "." + res.Action, Target: res.Name, TargetName: res.Name, Via: "assistant"})
	return res, nil
}

func (r *run) runJob(in map[string]any) (any, error) {
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	name := s(in, "job")
	if err := r.approveInfra(fmt.Sprintf("Run the job %q now", name), ""); err != nil {
		return nil, err
	}
	run, err := i.RunJob(r.ctx, r.wsID, name)
	if err != nil {
		return nil, err
	}
	return map[string]any{"run": run.ID, "status": run.Status, "note": "Check its result with get_job_runs."}, nil
}

func (r *run) getJobRuns(in map[string]any) (any, error) {
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	runs, err := i.Runs(r.ctx, r.wsID, s(in, "job"), 5)
	if err != nil {
		return nil, err
	}
	for k := range runs {
		if o := runs[k].Output; len(o) > 4<<10 {
			runs[k].Output = "..." + o[len(o)-4<<10:]
		}
	}
	return map[string]any{"runs": runs}, nil
}
