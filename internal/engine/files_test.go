package engine_test

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/script"
	"capivaraflow/internal/store"
)

// asked keeps whom a step that applies files acts as.
type asked struct{ as []engine.Acting }

func (a *asked) Apply(_ context.Context, as engine.Acting, _ []nodes.File, _ nodes.FilesOpts) ([]nodes.Applied, error) {
	a.as = append(a.as, as)
	return nil, nil
}

// A step that applies files acts as the person who published the workflow,
// whoever or whatever started it; a draft acts as the person testing it.
func TestWhoAnswersForARun(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	reg.Register(testNode{d: nodes.Descriptor{Type: "test.files", DisplayName: "Files", Outputs: []string{"main"}}, exec: func(c nodes.Context) (nodes.Result, error) {
		f, err := c.Files()
		if err != nil {
			return nil, err
		}
		_, err = f.Apply(c.Ctx(), nil, nodes.FilesOpts{})
		return nodes.Main(c.Input()), err
	}})
	eng := engine.New(reg, script.New(time.Second), st, eventbus.New(), crypto.TestVault(), nil, engine.Options{Workers: 1},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	run, cancel := context.WithCancel(ctx)
	t.Cleanup(func() { cancel(); eng.Stop() })
	eng.Start(run)

	workflow := func(name string, ops ...domain.PatchOp) domain.Workflow {
		t.Helper()
		g, _, err := domain.ApplyPatch(domain.Graph{}, append([]domain.PatchOp{{Op: "add_node", ID: "t", Type: "trigger.called", Name: "Start"}}, ops...))
		if err != nil {
			t.Fatal(err)
		}
		wf := domain.Workflow{WorkspaceID: "ws", Name: name, Graph: g}
		if err := st.CreateWorkflow(ctx, &wf); err != nil {
			t.Fatal(err)
		}
		return wf
	}
	deploy := workflow("Deploy", domain.PatchOp{Op: "add_node", ID: "f", Type: "test.files", Name: "Apply files"}, domain.PatchOp{Op: "connect", Source: "t", Target: "f"})
	caller := workflow("Caller", domain.PatchOp{Op: "add_node", ID: "c", Type: "flow.call", Name: "Call", Params: map[string]any{"workflowId": deploy.ID}},
		domain.PatchOp{Op: "connect", Source: "t", Target: "c"})

	do := func(wf domain.Workflow, mode domain.ExecMode, version *string, by string) (engine.Acting, string) {
		t.Helper()
		got := &asked{}
		eng.SetFiles(got)
		ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: wf.ID, VersionID: version, Mode: mode, Graph: wf.Graph, CreatedBy: by}
		if err := eng.Submit(ctx, ex); err != nil {
			t.Fatal(err)
		}
		wctx, stop := context.WithTimeout(ctx, 10*time.Second)
		defer stop()
		done, err := eng.Wait(wctx, "ws", ex.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.as) != 1 {
			return engine.Acting{}, done.Error
		}
		if as := got.as[0]; as.WorkspaceID != "ws" || as.WorkflowID != deploy.ID || as.Step != "Apply files" || as.ExecutionID == "" {
			t.Errorf("what asks: %+v", as)
		}
		return got.as[0], done.Error
	}

	const nobody = "nobody answers for what this run would change"
	for _, c := range []struct {
		mode      domain.ExecMode
		by, want  string
		assistant bool
	}{{domain.ModeManual, "ana", "ana", false}, {domain.ModeAgent, "ana", "ana", true}, {domain.ModeManual, "", "", false}, {domain.ModeWebhook, "ana", "", false}} {
		for _, wf := range []domain.Workflow{deploy, caller} {
			as, msg := do(wf, c.mode, nil, c.by)
			if as.UserID != c.want || as.Assistant != c.assistant || as.Publisher || (c.want == "") != strings.Contains(msg, nobody) {
				t.Errorf("a draft (%s, %s of %q): %+v %s", wf.Name, c.mode, c.by, as, msg)
			}
			if called := c.want != "" && wf.ID == caller.ID; called != slices.Equal(as.Callers, []string{caller.ID}) {
				t.Errorf("a draft (%s): called by %v", wf.Name, as.Callers)
			}
		}
	}

	v, err := st.PublishWorkflow(ctx, deploy, "first", "bruno")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []domain.ExecMode{domain.ModeWebhook, domain.ModeManual, domain.ModeSchedule} {
		if as, msg := do(deploy, mode, &v.ID, "ana"); as.UserID != "bruno" || !as.Publisher || as.Assistant || msg != "" {
			t.Errorf("published, %s: %+v %s", mode, as, msg)
		}
	}
	// Called by a draft, it is still what was published.
	if as, msg := do(caller, domain.ModeAgent, nil, "ana"); as.UserID != "bruno" || !as.Publisher || !as.Assistant || msg != "" {
		t.Errorf("published and called by a draft: %+v %s", as, msg)
	}
	gone := "no-such-version"
	if _, msg := do(deploy, domain.ModeWebhook, &gone, ""); !strings.Contains(msg, "finding who published this workflow") {
		t.Errorf("a version that went away: %s", msg)
	}
	eng.SetFiles(nil)
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: deploy.ID, Mode: domain.ModeManual, Graph: deploy.Graph, CreatedBy: "ana"}
	if err := eng.Submit(ctx, ex); err != nil {
		t.Fatal(err)
	}
	if done, err := eng.Wait(ctx, "ws", ex.ID); err != nil || !strings.Contains(done.Error, "files cannot be applied on this server") {
		t.Errorf("a server that applies none: %+v %v", done, err)
	}
}
