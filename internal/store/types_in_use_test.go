package store

import (
	"context"
	"testing"

	"capivaraflow/internal/domain"
)

// A type counts while a workflow holds it as drawn or as published, once per
// workflow, and for each connection.
func TestTypesInUse(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	u, ws := seed(t, st)
	graph := func(types ...string) domain.Graph {
		g := domain.Graph{}
		for _, typ := range types {
			g.Nodes = append(g.Nodes, domain.Node{ID: domain.NewID(), Name: domain.NewID(), Type: typ})
		}
		return g
	}
	wf := &domain.Workflow{WorkspaceID: ws.ID, Name: "Orders", Graph: graph("shop.orders", "shop.orders", "core.set"), CreatedBy: u.ID}
	must(t, st.CreateWorkflow(ctx, wf))
	if _, err := st.PublishWorkflow(ctx, *wf, "", u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveWorkflowGraph(ctx, wf.ID, wf.Revision, graph("core.set", "mail.send")); err != nil {
		t.Fatal(err)
	}
	must(t, st.CreateCredential(ctx, &domain.Credential{WorkspaceID: ws.ID, Name: "Shop", Type: "shop.key", Data: []byte("x"), CreatedBy: u.ID}))
	got, err := st.TypesInUse(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for typ, n := range map[string]int{"shop.orders": 1, "core.set": 1, "mail.send": 1, "shop.key": 1, "shop.other": 0} {
		if got[typ] != n {
			t.Errorf("%s: %d, want %d", typ, got[typ], n)
		}
	}
}
