package engine_test

import (
	"context"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// auditNode stands in for an infrastructure node.
type auditNode struct{}

func (auditNode) Descriptor() nodes.Descriptor {
	return nodes.Descriptor{Type: "test.audit", Version: 1, DisplayName: "Audit", Category: "infra", Risk: nodes.RiskWrite}
}

func (auditNode) Execute(c nodes.Context) (nodes.Result, error) {
	c.Log("creating %s", "web")
	c.Audit("infra.container.created", "web", map[string]any{"image": "nginx"})
	return nodes.Main([]domain.Item{{"ok": true}}), nil
}

func TestNodeLogsAndAuditReachTheProject(t *testing.T) {
	eng, st := setup(t)
	eng.Registry().Register(auditNode{})
	ctx := context.Background()
	p := &domain.Project{WorkspaceID: "ws", Name: "Infra"}
	if err := st.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	g, _, err := domain.ApplyPatch(domain.Graph{}, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "c", Type: "core.code", Name: "Say", Params: map[string]any{"code": "console.log('hello', 42); return items"}},
		{Op: "add_node", ID: "a", Type: "test.audit", Name: "Deploy"},
		{Op: "connect", Source: "t", Target: "c"},
		{Op: "connect", Source: "c", Target: "a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	wf := &domain.Workflow{WorkspaceID: "ws", ProjectID: p.ID, Name: "Deploy web", Graph: g}
	if err := st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: wf.ID, Mode: domain.ModeManual, Graph: g, CreatedBy: "u1"}
	if err := eng.Submit(ctx, ex); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res, err := eng.Wait(wctx, "", ex.ID)
	if err != nil || res.Status != domain.StatusSuccess {
		t.Fatalf("run: %v %s %s", err, res.Status, res.Error)
	}
	stored, err := st.Execution(ctx, "ws", ex.ID)
	if err != nil {
		t.Fatal(err)
	}
	logs := map[string][]domain.LogLine{}
	for _, r := range stored.NodeRuns {
		logs[r.NodeName] = r.Logs
	}
	if len(logs["Say"]) != 1 || logs["Say"][0].Message != "hello 42" {
		t.Fatalf("code logs = %+v", logs["Say"])
	}
	if len(logs["Deploy"]) != 2 {
		t.Fatalf("deploy logs = %+v", logs["Deploy"])
	}

	evs, err := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: "ws", ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 {
		t.Fatalf("events = %+v", evs)
	}
	e := evs[0]
	if e.Actor != domain.ActorWorkflow || e.Action != "infra.container.created" || e.ExecutionID != ex.ID ||
		e.WorkflowID != wf.ID || e.UserID != "u1" || e.Details["node"] != "Deploy" {
		t.Fatalf("event = %+v", e)
	}
	if other, _ := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: "ws", ProjectID: "other"}); len(other) != 0 {
		t.Fatalf("leaked into another project: %+v", other)
	}
	if infra, _ := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: "ws", ActionPrefix: "workflow."}); len(infra) != 0 {
		t.Fatalf("action filter: %+v", infra)
	}
}
