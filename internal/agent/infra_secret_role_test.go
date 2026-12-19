package agent

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
)

// An editor (no right to manage secrets) cannot diff or apply secret
// documents through the assistant: even the dry run would tell whether a
// guessed value matches.
func TestEditorCannotProbeSecrets(t *testing.T) {
	e := newInfraEnv(t)
	if err := e.st.UpsertMember(context.Background(), e.ws, e.user.ID, domain.RoleEditor); err != nil {
		t.Fatal(err)
	}
	const secret = "kind: secret\nname: db\ndata: {password: guess}\n"
	f := &fakeInfra{outcomes: []infra.Outcome{{Kind: "secret", Name: "db", Action: infra.ActUnchanged}}}
	r, _ := e.run(f, domain.AgentAuto)
	if _, err := r.diffInfra(map[string]any{"yaml": secret}); err == nil || !strings.Contains(err.Error(), "cannot change secrets") {
		t.Fatalf("diff: %v", err)
	}
	if _, err := r.applyInfra(map[string]any{"yaml": secret}); err == nil || !strings.Contains(err.Error(), "cannot change secrets") {
		t.Fatalf("apply: %v", err)
	}
	if _, err := r.createInfra(map[string]any{"yaml": secret}); err == nil || !strings.Contains(err.Error(), "cannot change secrets") {
		t.Fatalf("create: %v", err)
	}
	if calls := f.called(); len(calls) != 0 || f.diffCtx != nil {
		t.Fatalf("the infrastructure was asked: %v", calls)
	}
	// Other documents are still diffed, but without the right to secrets.
	if _, err := r.diffInfra(map[string]any{"yaml": "kind: deployment\nname: api\nimage: api:1\n"}); err != nil {
		t.Fatal(err)
	}
	if f.diffCtx == nil || infra.SecretsAllowed(f.diffCtx) {
		t.Fatal("an editor's diff may read secrets")
	}
	// The owner (Bootstrap's role) may.
	if err := e.st.UpsertMember(context.Background(), e.ws, e.user.ID, domain.RoleOwner); err != nil {
		t.Fatal(err)
	}
	if _, err := r.diffInfra(map[string]any{"yaml": secret}); err != nil {
		t.Fatalf("owner diff: %v", err)
	}
	if !infra.SecretsAllowed(f.diffCtx) {
		t.Fatal("the owner's diff cannot see secrets")
	}
}
