package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/manifest"
)

// Infra is what the assistant uses to see and change applications, routes
// and jobs (infra.Manager).
type Infra interface {
	Inventory(ctx context.Context, ws string) ([]infra.Item, error)
	Export(ctx context.Context, ws, kind, name string) ([]byte, error)
	Apply(ctx context.Context, ws, userID string, data []byte, dryRun bool) (infra.Result, error)
	RunJob(ctx context.Context, ws, name string) (domain.JobRun, error)
	Runs(ctx context.Context, ws, name string, limit int) ([]domain.JobRun, error)
	CheckRoute(ctx context.Context, ws, name, path string) (infra.Check, error)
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
func (r *run) approveInfra(summary string, diff []string) error {
	if r.opts.Mode == domain.AgentAuto {
		return nil
	}
	ans, err := r.ask("infra", map[string]any{"summary": summary, "diff": diff})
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

// approveSecrets asks about a change that gives containers the values of
// connections, whatever the mode, and takes only the yes of someone who may
// manage the workspace's connections.
func (r *run) approveSecrets(summary string, diff, connections []string) error {
	names := strings.Join(connections, ", ")
	ans, err := r.ask("infra", map[string]any{"diff": diff, "connections": connections,
		"summary": summary + ". Its containers will read the connection " + names + " (only an owner or admin of the workspace can approve this)"})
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
	if !ans.ManagesConnections {
		return errors.New("The person who approved may not manage the workspace's connections, so the containers cannot read " + names +
			". Tell the user an owner or admin of the workspace has to approve this change, and stop here.")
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
	} else if kind != "application" && kind != "route" && kind != "job" && kind != "image" {
		return nil, fmt.Errorf("apply_infra takes application, route, job or image files, not %s", kind)
	}
	// A change that makes a container read a connection is as sensitive as
	// seeing the connection: the assistant may not decide it. It is always
	// shown to a person, auto mode included, and only an owner or admin of
	// the workspace can approve it.
	ctx := r.ctx
	// What it creates goes into the project of the workflow being built,
	// unless the file names another one.
	if wf, err := r.a.store.Workflow(r.ctx, r.wsID, r.wfID); err == nil && wf.ProjectID != "" {
		ctx = infra.WithProject(ctx, wf.ProjectID)
	}
	check, err := i.Apply(ctx, r.wsID, r.user.ID, data, true)
	var need *infra.SecretsNeeded
	if errors.As(err, &need) {
		ctx = infra.AllowSecrets(ctx)
		check, err = i.Apply(ctx, r.wsID, r.user.ID, data, true)
	}
	if err != nil {
		return nil, err
	}
	if check.Action == "unchanged" {
		return check, nil
	}
	var before []byte
	if check.Action == "updated" {
		before, _ = i.Export(r.ctx, r.wsID, check.Kind, check.Name)
	}
	after, err := manifest.NormalizeInfra(data)
	if err != nil {
		return nil, err
	}
	diff := lineDiff(string(before), string(after))
	if need != nil {
		if err := r.approveSecrets(check.Message, diff, need.Connections); err != nil {
			return nil, err
		}
	} else if err := r.approveInfra(check.Message, diff); err != nil {
		return nil, err
	}
	actx := domain.WithRevisionInfo(ctx, domain.RevisionInfo{Source: domain.RevisionAssistant, Actor: r.user.ID})
	res, err := i.Apply(actx, r.wsID, r.user.ID, data, false)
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
	if err := r.approveInfra(fmt.Sprintf("Run the job %q now", name), nil); err != nil {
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

func (r *run) checkRoute(in map[string]any) (any, error) {
	i, err := r.infraOrErr()
	if err != nil {
		return nil, err
	}
	return i.CheckRoute(r.ctx, r.wsID, s(in, "route"), s(in, "path"))
}

// lineDiff lists the lines of after, each starting with "+ " when new,
// "- " for lines of before that are gone, or "  " when unchanged.
func lineDiff(before, after string) []string {
	a, b := splitLines(before), splitLines(after)
	// Longest common subsequence, from the end.
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			out = append(out, "  "+a[i])
			i, j = i+1, j+1
		case i < len(a) && (j == len(b) || lcs[i+1][j] >= lcs[i][j+1]):
			out = append(out, "- "+a[i])
			i++
		default:
			out = append(out, "+ "+b[j])
			j++
		}
	}
	return out
}

func splitLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
