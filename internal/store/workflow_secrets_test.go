package store

import (
	"context"
	"errors"
	"testing"

	"capivaraflow/internal/domain"
)

// A secret's values never reach a stored workflow, made or saved.
func TestWorkflowGraphKeepsNoSecretValues(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	bad := domain.Graph{Nodes: []domain.Node{{ID: "s", Name: "DB", Type: domain.SecretStepType, Params: map[string]any{"resource": "name: db\ndata: {password: x}"}}}, Edges: []domain.Edge{}}
	if err := st.CreateWorkflow(ctx, &domain.Workflow{WorkspaceID: "ws", Name: "A", Graph: bad}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("create: %v", err)
	}
	wf := domain.Workflow{WorkspaceID: "ws", Name: "B"}
	if err := st.CreateWorkflow(ctx, &wf); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveWorkflowGraph(ctx, wf.ID, 0, bad); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("save: %v", err)
	}
}
