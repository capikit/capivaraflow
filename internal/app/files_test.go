package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/api"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/store"
)

// The files of a run are applied with what the person it acts as may do
// now: one who left, or may only look, changes nothing any more.
func TestRunFilesActAsAPersonDoesNow(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	owner := &domain.User{Email: "ana@example.com", Name: "Ana Lima"}
	other := &domain.User{Email: "bruno@example.com", Name: "Bruno Reis"}
	for _, u := range []*domain.User{owner, other} {
		if err := st.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := st.CreateWorkspace(ctx, "Harbor Coffee", owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	f := newRunFiles(st)
	as := engine.Acting{WorkspaceID: ws.ID, WorkflowID: "wf", UserID: other.ID, Publisher: true}
	files := []nodes.File{{Name: "data.yaml", Data: []byte("kind: volume\nname: data\n")}}

	// While the server starts, a step waits for the API, and a run that
	// was stopped does not.
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.Apply(stopped, as, files, nodes.FilesOpts{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("a stopped run: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(api.Deps{Store: st, Infra: &infra.Manager{Store: st}, Log: log})
	srv.Handler()
	f.serve(srv)
	f.serve(nil) // only the first counts

	refused := func(want string) {
		t.Helper()
		if got, err := f.Apply(ctx, as, files, nodes.FilesOpts{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("applied %v %v, want it refused with %q", got, err, want)
		}
	}
	const again = ": someone who may change it publishes the workflow again"
	refused("Bruno Reis, who published this workflow, is not in this workspace any more" + again)
	if err := st.UpsertMember(ctx, ws.ID, other.ID, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	refused("Bruno Reis, who published this workflow, may not change this workspace" + again)
	as.Publisher = false
	refused("Bruno Reis, who is testing this workflow, may not change this workspace")
	as.UserID = "gone"
	refused("the person who is testing this workflow has no account here any more")

	as.UserID = other.ID
	if err := st.UpsertMember(ctx, ws.ID, other.ID, domain.RoleEditor); err != nil {
		t.Fatal(err)
	}
	if got, err := f.Apply(ctx, as, files, nodes.FilesOpts{DryRun: true}); err != nil || len(got) != 1 || got[0].Action != "created" {
		t.Fatalf("what would change: %+v %v", got, err)
	}
	if got, err := f.Apply(ctx, as, files, nodes.FilesOpts{}); err != nil || len(got) != 1 || !got[0].Changed() {
		t.Fatalf("applied: %+v %v", got, err)
	}
	now := time.Now()
	other.DisabledAt = &now
	if err := st.UpdateAccount(ctx, *other); err != nil {
		t.Fatal(err)
	}
	refused("Bruno Reis, who is testing this workflow, is not in this workspace any more")
}
