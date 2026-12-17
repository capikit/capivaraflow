package agent

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/store"
)

func TestLineDiff(t *testing.T) {
	got := strings.Join(lineDiff("a: 1\nreplicas: 2\nc: 3\n", "a: 1\nreplicas: 1\nc: 3\nd: 4\n"), "|")
	want := "  a: 1|- replicas: 2|+ replicas: 1|  c: 3|+ d: 4"
	if got != want {
		t.Fatalf("got %q", got)
	}
	if got := lineDiff("", "x: 1\n"); len(got) != 1 || got[0] != "+ x: 1" {
		t.Fatalf("new file: %q", got)
	}
}

// secretInfra refuses a new connection reference unless the context carries
// the permission, as infra.Manager does.
type secretInfra struct {
	Infra
	applied bool
}

func (s *secretInfra) Apply(ctx context.Context, _, _ string, _ []byte, dryRun bool) (infra.Result, error) {
	if !infra.SecretsAllowed(ctx) {
		return infra.Result{}, &infra.SecretsNeeded{Connections: []string{"main-db"}}
	}
	s.applied = s.applied || !dryRun
	return infra.Result{Kind: "application", Name: "db", Action: "created", Message: `application "db" would be created`}, nil
}

// A change that gives a container a connection is asked about even in auto
// mode, and only the yes of someone who manages connections applies it.
func TestApplyInfraAsksBeforeGivingAConnection(t *testing.T) {
	const file = "application: db\nimage: postgres:17\nenv:\n  POSTGRES_PASSWORD: { secret: main-db, key: password }\n"
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	u := &domain.User{Email: "a@example.test", Name: "A", PasswordHash: "x"}
	ws, err := st.Bootstrap(context.Background(), u, "W")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		answer  Answer
		applied bool
	}{
		{"an owner approves", Answer{Approved: true, ManagesConnections: true}, true},
		{"an editor approves", Answer{Approved: true}, false},
		{"refused", Answer{ManagesConnections: true}, false},
	} {
		fake := &secretInfra{}
		a := &Agent{store: st, bus: eventbus.New(), asks: map[string]*interaction{}, infra: fake}
		r := &run{a: a, ctx: context.Background(), wsID: ws.ID, wfID: "wf", user: *u, opts: Options{Mode: domain.AgentAuto}}
		done := make(chan error, 1)
		go func() {
			_, err := r.applyInfra(map[string]any{"yaml": file})
			done <- err
		}()
		var asked map[string]any
		for i := 0; i < 200 && asked == nil; i++ {
			if p := a.Pending("wf"); len(p) > 0 {
				asked = p[0]
			} else {
				time.Sleep(5 * time.Millisecond)
			}
		}
		if asked == nil {
			t.Fatalf("%s: nobody was asked", c.name)
		}
		if sum, _ := asked["summary"].(string); !strings.Contains(sum, "main-db") {
			t.Errorf("%s: the request does not name the connection: %q", c.name, sum)
		}
		if err := a.Resolve(ws.ID, asked["id"].(string), c.answer); err != nil {
			t.Fatal(err)
		}
		if err := <-done; (err == nil) != c.applied || fake.applied != c.applied {
			t.Errorf("%s: err %v, applied %v", c.name, err, fake.applied)
		}
	}
}

// projectInfra records the project the assistant's change is made in.
type projectInfra struct {
	Infra
	project string
}

func (p *projectInfra) Apply(ctx context.Context, _, _ string, _ []byte, dryRun bool) (infra.Result, error) {
	p.project = infra.ProjectFrom(ctx)
	return infra.Result{Kind: "route", Name: "shop", Action: "created", Message: `route "shop" created`}, nil
}

func (p *projectInfra) Export(context.Context, string, string, string) ([]byte, error) {
	return nil, nil
}

// Infrastructure the assistant creates while building a workflow goes into
// that workflow's project.
func TestApplyInfraUsesTheWorkflowsProject(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	u := &domain.User{Email: "a@example.test", Name: "A", PasswordHash: "x"}
	ws, err := st.Bootstrap(ctx, u, "W")
	if err != nil {
		t.Fatal(err)
	}
	p := &domain.Project{WorkspaceID: ws.ID, Name: "Shop"}
	if err := st.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	wf := &domain.Workflow{WorkspaceID: ws.ID, ProjectID: p.ID, Name: "Orders"}
	if err := st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatal(err)
	}
	fake := &projectInfra{}
	a := &Agent{store: st, bus: eventbus.New(), asks: map[string]*interaction{}, infra: fake}
	r := &run{a: a, ctx: ctx, wsID: ws.ID, wfID: wf.ID, user: *u, opts: Options{Mode: domain.AgentAuto}}
	if _, err := r.applyInfra(map[string]any{"yaml": "route: shop\nhost: shop.example.com\nto: { app: shop }\n"}); err != nil {
		t.Fatal(err)
	}
	if fake.project != p.ID {
		t.Fatalf("project %q, want %q", fake.project, p.ID)
	}
}
