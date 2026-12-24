package infra

import (
	"context"
	"fmt"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/runconfig"
)

type jobKind struct{ m *Manager }

// Jobs.

func (m *Manager) jobObject(ctx context.Context, j domain.Job, vols map[string]string) resource.Object {
	if vols == nil {
		vols = m.Supply().VolumeNames(ctx, j.WorkspaceID)
	}
	spec := resource.JobSpec{Container: containerOut(j.Image, j.Registry, j.Command, j.Env, j.SecretEnv, j.Files, j.Volumes, j.Network, j.MemoryMB, j.CPUs, j.Lifecycle, vols),
		Schedule: j.Schedule, Paused: j.Paused, Retries: j.Retries}
	spec.Runtime, spec.Helpers = j.Runtime, helpersOut(j.Helpers, vols)
	if j.TimeoutSec != 3600 {
		spec.TimeoutSec = j.TimeoutSec
	}
	if j.Concurrency != domain.ConcurrencySkip {
		spec.Concurrency = j.Concurrency
	}
	if j.HistoryLimit != domain.DefaultJobHistory {
		spec.HistoryLimit = j.HistoryLimit
	}
	status := &resource.Status{State: resource.StateIdle, Summary: "never ran"}
	details := map[string]any{}
	if m.Jobs != nil {
		if n := m.Jobs.Running(j.ID); n > 0 {
			status.State, status.Summary = resource.StateProgressing, fmt.Sprintf("%d running", n)
			details["running"] = n
		}
		if next := m.Jobs.Next(j.ID); next != nil && !j.Paused {
			details["next"] = next
		}
	}
	if runs, err := m.Store.JobRuns(ctx, j.ID, 1); err == nil && len(runs) == 1 {
		last := runs[0]
		details["last"] = map[string]any{"id": last.ID, "status": last.Status, "exitCode": last.ExitCode, "startedAt": last.StartedAt, "finishedAt": last.FinishedAt}
		if status.State == resource.StateIdle {
			status.Summary = "last run: " + last.Status
			if last.Status == "error" {
				status.State, status.Reason, status.Message = resource.StateFailed, "LastRunFailed", last.Error
				if status.Message == "" {
					status.Message = fmt.Sprintf("the last run ended with exit code %d", last.ExitCode)
				}
			}
		}
	}
	if j.Paused && status.State == resource.StateIdle {
		status.Summary += " (paused)"
	}
	if len(details) > 0 {
		status.Details = details
	}
	return resource.Object{Kind: "job", Name: j.Name, Project: m.ProjectName(ctx, j.WorkspaceID, j.ProjectID),
		Spec: resource.EncodeSpec(spec), Status: status, Meta: &resource.Meta{CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt, CreatedBy: j.CreatedBy}}
}

func (k jobKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	list, err := k.m.Store.Jobs(ctx, ws)
	if err != nil {
		return nil, err
	}
	vols := k.m.Supply().VolumeNames(ctx, ws)
	out := make([]resource.Object, 0, len(list))
	for _, j := range list {
		out = append(out, k.m.jobObject(ctx, j, vols))
	}
	return out, nil
}

func (k jobKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	j, err := k.m.Store.Job(ctx, ws, name)
	if err != nil || j.Name != name {
		return resource.Object{}, fmt.Errorf("%w: job %q", domain.ErrNotFound, name)
	}
	return k.m.jobObject(ctx, j, nil), nil
}

func (k jobKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt Opts) error {
	var spec resource.JobSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	parts, err := k.m.containerIn(ctx, ws, spec.Container)
	if err != nil {
		return err
	}
	j := domain.Job{WorkspaceID: ws, Name: obj.Name, Image: spec.Image, Registry: spec.Registry, Command: spec.Command,
		Env: parts.env, SecretEnv: parts.secretEnv, Files: parts.files, Volumes: parts.vols, Network: parts.network, Lifecycle: parts.lifecycle,
		MemoryMB: spec.MemoryMB, CPUs: spec.CPUs, Schedule: spec.Schedule, Paused: spec.Paused, TimeoutSec: spec.TimeoutSec,
		Retries: spec.Retries, Concurrency: spec.Concurrency, HistoryLimit: spec.HistoryLimit, CreatedBy: opt.UserID, Runtime: spec.Runtime, Helpers: parts.helpers}
	if j.ProjectID, err = k.m.ProjectRef(ctx, ws, obj.Project); err != nil {
		return err
	}
	if opt.DryRun {
		var before []string
		if c, err := k.m.Store.Job(ctx, ws, j.Name); err == nil {
			before = c.Secrets()
		}
		if err := j.Normalize(); err != nil {
			return err
		}
		if err := k.m.checkSecrets(ctx, ws, before, j.Secrets(), runconfig.OfJob(j)); err != nil {
			return err
		}
		return k.m.checkRegistry(ctx, ws, j.Image, j.Registry)
	}
	_, err = k.m.SaveJob(ctx, j)
	return err
}

func (k jobKind) Remove(ctx context.Context, ws string, obj resource.Object, opt Opts) error {
	j, err := k.m.Store.Job(ctx, ws, obj.Name)
	if err != nil {
		return err
	}
	if k.m.Jobs != nil && k.m.Jobs.Running(j.ID) > 0 {
		_ = k.m.Jobs.Stop(ctx, j.ID, "")
	}
	return k.m.DeleteJob(ctx, ws, j.ID)
}

func (k jobKind) Act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt Opts) (any, error) {
	j, err := k.m.Store.Job(ctx, ws, obj.Name)
	if err != nil {
		return nil, err
	}
	switch action {
	case "run":
		if opt.DryRun {
			return map[string]any{"message": "job " + j.Name + " would start a run"}, nil
		}
		return k.m.RunJob(ctx, ws, j.Name)
	case "runs":
		return k.m.Store.JobRuns(ctx, j.ID, 50)
	case "stop":
		if k.m.Jobs == nil {
			return nil, ErrUnavailable
		}
		if opt.DryRun {
			return map[string]any{"message": "job " + j.Name + " would stop"}, nil
		}
		if err := k.m.Jobs.Stop(ctx, j.ID, desk.ArgString(args, "run")); err != nil {
			return nil, err
		}
		return map[string]any{"message": "stopping"}, nil
	case "logs":
		runs, err := k.m.Store.JobRuns(ctx, j.ID, 200)
		if err != nil {
			return nil, err
		}
		want := desk.ArgString(args, "run")
		// A run by its id, or by the start of it when only one run has it.
		var picked []domain.JobRun
		for _, r := range runs {
			if want == "" || r.ID == want {
				picked = []domain.JobRun{r}
				break
			}
			if strings.HasPrefix(r.ID, want) {
				picked = append(picked, r)
			}
		}
		if len(picked) > 1 {
			return nil, domain.Invalid("run", fmt.Sprintf("%d runs start with %q: give more of the id", len(picked), want))
		}
		if len(picked) == 1 {
			r := picked[0]
			out := r.Output
			if n := desk.ArgInt(args, "tail"); n > 0 {
				lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
				if len(lines) > n {
					out = strings.Join(lines[len(lines)-n:], "\n") + "\n"
				}
			}
			return map[string]any{"run": r.ID, "status": r.Status, "output": out}, nil
		}
		if want != "" {
			return nil, fmt.Errorf("%w: job %s has no run %q", domain.ErrNotFound, j.Name, want)
		}
		return nil, fmt.Errorf("%w: job %s has not run yet", domain.ErrNotFound, j.Name)
	case "events":
		return k.m.ObjectEvents(ctx, ws, domain.EventKindJob, j.Name, domain.InfraEventQuery{Limit: 50})
	}
	return nil, domain.Invalid("action", "unknown action "+action)
}
