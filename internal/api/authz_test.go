package api

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// tenants is the fixture's admin with workspace A, and a second user who
// owns only workspace B.
type tenants struct {
	*ctlFixture
	keyA, keyB string
	wsB        string
	userB      domain.User
}

func twoTenants(t *testing.T) tenants {
	t.Helper()
	f := ctlServer(t)
	ctx := context.Background()
	b := &domain.User{Email: "b@example.com", Name: "B"}
	if err := f.st.CreateUser(ctx, b); err != nil {
		t.Fatal(err)
	}
	wsB, err := f.st.CreateWorkspace(ctx, "B", b.ID)
	if err != nil {
		t.Fatal(err)
	}
	return tenants{ctlFixture: f, keyA: os.Getenv("CAPIVARAFLOW_TOKEN"), keyB: f.key(t, b.ID, "b"), wsB: wsB.ID, userB: *b}
}

// A member of one workspace cannot list the versions of a workflow of
// another workspace by naming its id under their own workspace.
func TestVersionsStayInTheirWorkspace(t *testing.T) {
	f := twoTenants(t)
	ctx := context.Background()
	wf := &domain.Workflow{WorkspaceID: f.ws, Name: "secret", CreatedBy: f.admin.ID}
	if err := f.st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.PublishWorkflow(ctx, *wf, "v1", f.admin.ID); err != nil {
		t.Fatal(err)
	}
	code, body, _ := doReq(t, "GET", f.server+"/api/v1/workspaces/"+f.wsB+"/workflows/"+wf.ID+"/versions", f.keyB, nil)
	if code != http.StatusNotFound {
		t.Fatalf("B listing A's versions: %d %s, want 404", code, body)
	}
	code, body, _ = doReq(t, "GET", f.server+"/api/v1/workspaces/"+f.ws+"/workflows/"+wf.ID+"/versions", f.keyA, nil)
	if code != http.StatusOK || !strings.Contains(body, `"number":1`) {
		t.Fatalf("A listing own versions: %d %s", code, body)
	}
}
