package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
)

// overviewInfra is a fakeInfra that also answers the overview's reads.
type overviewInfra struct {
	*fakeInfra
	ctrs  map[string]container.Info
	acted []string
	err   error
	q     domain.InfraEventQuery
}

func (o *overviewInfra) Summary(context.Context, string) (infra.Summary, error) {
	return infra.Summary{Kinds: map[string]infra.Tally{"container": {Total: 1, OK: 1}}, Failed: []infra.Problem{}}, nil
}

func (o *overviewInfra) Containers(context.Context, string) ([]container.Info, error) {
	if o.err != nil {
		return nil, o.err
	}
	var out []container.Info
	for _, c := range o.ctrs {
		out = append(out, c)
	}
	return out, nil
}

func (o *overviewInfra) Container(_ context.Context, _, ref string) (container.Info, error) {
	if c, ok := o.ctrs[ref]; ok {
		return c, nil
	}
	return container.Info{}, domain.ErrNotFound
}

func (o *overviewInfra) ContainerLogs(_ context.Context, _, ref string, tail int) ([]container.LogLine, error) {
	return []container.LogLine{{Text: ref + " says hi"}}, nil
}

func (o *overviewInfra) ContainerAct(_ context.Context, _, ref, action string) (container.Info, error) {
	if o.err != nil {
		return container.Info{}, o.err
	}
	o.acted = append(o.acted, action+" "+ref)
	return o.ctrs[ref], nil
}

func (o *overviewInfra) Quota(context.Context, string) (infra.QuotaView, error) {
	return infra.QuotaView{Quota: domain.Quota{MemoryMB: 512}}, nil
}

func (o *overviewInfra) Usage(context.Context, string) (infra.UsageReport, error) {
	return infra.UsageReport{Available: true, Containers: []container.Usage{{ID: "c1", CPUPercent: 12, MemoryBytes: 1 << 20}}}, nil
}

func (o *overviewInfra) Events(_ context.Context, q domain.InfraEventQuery) ([]domain.InfraEvent, error) {
	o.q = q
	if o.err != nil {
		return nil, o.err
	}
	return []domain.InfraEvent{{Reason: "Started"}}, nil
}

func TestInfraOverviewTools(t *testing.T) {
	e := newInfraEnv(t)
	// Without the overview (a plain Infra), the tools say so.
	r0, _ := e.run(&fakeInfra{}, domain.AgentAsk)
	for _, f := range []func(map[string]any) (any, error){r0.infraOverview, r0.infraEvents, r0.listContainers, r0.containerLogs, r0.containerAction, r0.getQuota} {
		if _, err := f(map[string]any{}); err == nil || !strings.Contains(err.Error(), "not available") {
			t.Fatalf("without the overview: %v", err)
		}
	}

	o := &overviewInfra{fakeInfra: &fakeInfra{}, ctrs: map[string]container.Info{
		"c1": {ID: "c1", Name: "web-1", Image: "nginx:1", State: "running", Labels: map[string]string{container.LabelWorkflow: "wf1"}},
	}}
	r, a := e.run(o, domain.AgentAsk)
	if out, err := r.infraOverview(nil); err != nil || out.(infra.Summary).Kinds["container"].OK != 1 {
		t.Fatalf("overview: %v %v", out, err)
	}
	if _, err := r.infraEvents(map[string]any{"kind": "container", "warnings": true, "limit": float64(7)}); err != nil || o.q.Kind != "container" || o.q.Type != domain.EventWarning || o.q.Limit != 7 || o.q.WorkspaceID != e.ws {
		t.Fatalf("events: %+v %v", o.q, err)
	}
	out, err := r.listContainers(nil)
	rows := out.(map[string]any)["containers"].([]containerRow)
	if err != nil || len(rows) != 1 || rows[0].CPUPercent != 12 || rows[0].Workflow != "wf1" {
		t.Fatalf("containers: %+v %v", rows, err)
	}
	if out, err := r.containerLogs(map[string]any{"container": "c1", "tail": float64(5)}); err != nil || out.([]container.LogLine)[0].Text != "c1 says hi" {
		t.Fatalf("logs: %v %v", out, err)
	}
	if out, err := r.getQuota(nil); err != nil || out.(infra.QuotaView).Quota.MemoryMB != 512 {
		t.Fatalf("quota: %v %v", out, err)
	}

	if _, err := r.containerAction(map[string]any{"container": "c1", "action": "fly"}); err == nil {
		t.Fatal("an unknown action")
	}
	if _, err := r.containerAction(map[string]any{"container": "zz", "action": "stop"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("another workspace's container: %v", err)
	}
	// Refused: nothing happens.
	if _, err, asked := answered(t, a, e.wf, Answer{Approved: false}, func() (any, error) {
		return r.containerAction(map[string]any{"container": "c1", "action": "stop"})
	}); err == nil || asked == nil || len(o.acted) != 0 {
		t.Fatalf("refused: %v %v %v", err, asked, o.acted)
	}
	out, err, asked := answered(t, a, e.wf, Answer{Approved: true}, func() (any, error) {
		return r.containerAction(map[string]any{"container": "c1", "action": "stop"})
	})
	if err != nil || asked == nil || len(o.acted) != 1 || out.(map[string]any)["name"] != "web-1" {
		t.Fatalf("stop: %v %v %v", out, err, o.acted)
	}
	out, err, _ = answered(t, a, e.wf, Answer{Approved: true}, func() (any, error) {
		return r.containerAction(map[string]any{"container": "c1", "action": "remove"})
	})
	if err != nil || out.(map[string]any)["removed"] != "web-1" {
		t.Fatalf("remove: %v %v", out, err)
	}
	list, _ := e.st.ListAudit(context.Background(), domain.AuditQuery{WorkspaceID: e.ws, ActionPrefix: "infra.container."})
	if len(list) != 2 || list[0].Via != "assistant" {
		t.Fatalf("audit: %+v", list)
	}

	// The engine's errors come back.
	o.err = errors.New("engine down")
	if _, err := r.infraEvents(nil); err == nil {
		t.Fatal("events error")
	}
	if _, err := r.listContainers(nil); err == nil {
		t.Fatal("containers error")
	}
	if _, err, _ := answered(t, a, e.wf, Answer{Approved: true}, func() (any, error) {
		return r.containerAction(map[string]any{"container": "c1", "action": "start"})
	}); err == nil {
		t.Fatal("action error")
	}
	o.err = nil

	// In plan mode nothing is changed.
	rp, _ := e.run(o, domain.AgentPlan)
	if _, err := rp.containerAction(map[string]any{"container": "c1", "action": "stop"}); err == nil {
		t.Fatal("plan mode changed a container")
	}
}

// A dry run of a write action needs no approval and changes nothing.
func TestInfraActionDryRun(t *testing.T) {
	e := newInfraEnv(t)
	f := &fakeInfra{actOut: map[string]any{"message": "would restart"}}
	r, _ := e.run(f, domain.AgentAsk)
	out, err := r.infraAction(map[string]any{"kind": "container", "name": "api", "action": "restart", "dry_run": true})
	if err != nil || !f.actOpt.DryRun || out.(map[string]any)["message"] != "would restart" {
		t.Fatalf("dry run: %v %v %+v", out, err, f.actOpt)
	}
}

// Autonomous stops and starts a copy without asking; removing one, with what
// its program wrote outside a volume, is asked about.
func TestContainerActionInAutoMode(t *testing.T) {
	e := newInfraEnv(t)
	for action, asks := range map[string]bool{"stop": false, "remove": true} {
		o := &overviewInfra{fakeInfra: &fakeInfra{}, ctrs: map[string]container.Info{"c1": {ID: "c1", Name: "web-1", Image: "nginx:1"}}}
		r, a := e.run(o, domain.AgentAuto)
		_, err, asked := answered(t, a, e.wf, Answer{Approved: true}, func() (any, error) {
			return r.containerAction(map[string]any{"container": "c1", "action": action})
		})
		if err != nil || (asked != nil) != asks || len(o.acted) != 1 {
			t.Errorf("%s: asked %v, err %v, done %v", action, asked, err, o.acted)
		}
	}
}
