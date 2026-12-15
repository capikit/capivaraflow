package api

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/ctl"
	"capivaraflow/internal/domain"
)

// The manifests folder applies files through the API in the process: it
// acts as the given user, without a token, and the audit log names it.
func TestInProcessApply(t *testing.T) {
	f := ctlServer(t)
	ctx := context.Background()
	c := ctl.NewInProcess(f.ws, f.api.InProcess(f.admin, "manifests"))
	res, err := ctl.Apply(ctx, c, []byte("table: quotes\ncolumns:\n  - name: price\n    type: number\n"), true, false)
	if err != nil || res.Kind != "table" || !strings.Contains(res.Message, "created") {
		t.Fatalf("apply: %+v %v", res, err)
	}
	if res, err = ctl.Apply(ctx, c, []byte("table: quotes\ncolumns:\n  - name: price\n    type: number\n"), true, false); err != nil || !strings.Contains(res.Message, "unchanged") {
		t.Fatalf("again: %+v %v", res, err)
	}
	evs, err := f.st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: f.ws, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range evs {
		if ev.Via == "manifests" && ev.UserID == f.admin.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("no audit entry via manifests: %+v", evs)
	}
	// Routes that need a person signed in stay closed to it.
	if err := c.Do(ctx, "POST", "/api-keys", map[string]any{"name": "x"}, nil); err == nil {
		t.Fatal("an in-process call minted an API key")
	}
}
