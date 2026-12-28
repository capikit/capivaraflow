package api

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"capivaraflow/internal/ctl"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// runs applies files as a step of a running workflow does.
type runs struct {
	*restSetup
	run  Run
	user domain.User
}

// newRuns is a server with a workflow whose run applies files for its admin.
func newRuns(t *testing.T) *runs {
	s := restServer(t)
	r := &runs{restSetup: s, user: s.ctlFixture.admin}
	r.run = Run{WorkflowID: r.workflow(t, "Deploy", nodes.ApplyFiles).ID, ExecutionID: "run-1", Step: "Apply files"}
	return r
}

// workflow makes a workflow with one step of a type.
func (r *runs) workflow(t *testing.T, name, step string) domain.Workflow {
	t.Helper()
	p, err := r.st.DefaultProject(context.Background(), r.ws)
	if err != nil {
		t.Fatal(err)
	}
	wf := domain.Workflow{WorkspaceID: r.ws, ProjectID: p.ID, Name: name, Graph: domain.Graph{Nodes: []domain.Node{
		{ID: domain.NewID(), Type: step, Name: "Step", Params: map[string]any{"volume": "shop-code"}}}}}
	if err := r.st.CreateWorkflow(context.Background(), &wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

// apply answers what happened, as "file kind/name action", or the refusal.
func (r *runs) apply(dryRun bool, files ...string) (string, error) {
	var in []nodes.File
	for i := 0; i < len(files); i += 2 {
		in = append(in, nodes.File{Name: files[i], Data: []byte(files[i+1])})
	}
	done, err := ctl.ApplyFiles(context.Background(), ctl.NewInProcess(r.ws, r.api.InProcessRun(r.user, r.run)), in, dryRun)
	var out []string
	for _, a := range done {
		out = append(out, fmt.Sprintf("%s %s/%s %s", a.File, a.Kind, a.Name, a.Action))
	}
	return strings.Join(out, "\n"), err
}

func (r *runs) want(t *testing.T, want string, files ...string) {
	t.Helper()
	if got, err := r.apply(false, files...); err != nil || got != want {
		t.Fatalf("applied:\n%s\n%v\nwant:\n%s", got, err, want)
	}
}

func (r *runs) refused(t *testing.T, want string, files ...string) {
	t.Helper()
	got, err := r.apply(false, files...)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("applied:\n%s\n%v\nwant it refused with %q", got, err, want)
	}
}

const (
	quotesTable = "table: quotes\ncolumns:\n  - {name: item, type: text}\n"
	quotesApp   = "app: Quotes\nslug: quotes\npages:\n  - title: Quotes\n    blocks:\n      - {type: table, x: 0, y: 0, w: 12, h: 8, with: {table: quotes}}\n"
	tellFlow    = "workflow: Tell the owner\nsteps:\n  - {name: Start, type: trigger.manual}\n  - {name: Say it, type: core.set, with: {values: {a: \"1\"}}}\n"
)

// Files that belong together are applied in the order that lets each find
// what it uses, whatever the order they are written in; applied again they
// change nothing.
func TestRunAppliesFiles(t *testing.T) {
	r := newRuns(t)
	files := []string{
		"a.yaml", quotesApp + "---\nkind: domain\nname: quotes.example.com\nto: app/quotes\n---\nkind: volume\nname: data\n",
		"b.yaml", "workflow: Save a quote\nsettings: {error_workflow: Tell the owner}\nsteps:\n  - {name: Start, type: trigger.manual}\n  - {name: Save, type: table.insert, with: {table: quotes, values: {item: tea}}}\n",
		"c.yaml", "# a file may start with a comment\n---\n" + tellFlow + "---\n" + quotesTable,
	}
	want := func(a string) string {
		return strings.Join([]string{"c.yaml table/quotes " + a, "a.yaml volume/data " + a, "c.yaml workflow/Tell the owner " + a,
			"b.yaml workflow/Save a quote " + a, "a.yaml app/quotes " + a, "a.yaml domain/quotes.example.com " + a}, "\n")
	}
	// Only saying what would change makes nothing.
	if got, err := r.apply(true, files...); err != nil || got != want("created") {
		t.Fatalf("what would change:\n%s\n%v", got, err)
	}
	if code, _ := r.restDo(t, "GET", "/infra/volume/data", r.admin, ""); code != 404 {
		t.Fatalf("a dry run made the volume: %d", code)
	}
	r.want(t, want("created"), files...)
	r.want(t, want("unchanged"), files...)

	// A file that goes away deletes nothing.
	r.want(t, "c.yaml table/quotes unchanged\nc.yaml workflow/Tell the owner unchanged", files[4:]...)
	for _, thing := range []string{"volume/data", "domain/quotes.example.com"} {
		if code, _ := r.restDo(t, "GET", "/infra/"+thing, r.admin, ""); code != 200 {
			t.Errorf("%s, once its file went away: %d", thing, code)
		}
	}

	// The workflows are published by whom the run acts as, and the changes
	// are in the activity as the workflow's.
	wfs, _ := r.st.WorkflowNames(context.Background(), r.ws)
	id, _ := wfs.ID("Tell the owner")
	wf, err := r.st.Workflow(context.Background(), r.ws, id)
	if err != nil || wf.PublishedVersionID == nil {
		t.Fatalf("the workflow is not published: %+v %v", wf, err)
	}
	if v, err := r.st.Version(context.Background(), *wf.PublishedVersionID); err != nil || v.CreatedBy != r.user.ID || v.Number != 1 {
		t.Fatalf("version: %+v %v", v, err)
	}
	var seen []string
	for _, e := range r.restAudit(t, "") {
		if e.Via != "workflow" {
			continue
		}
		seen = append(seen, e.Action)
		if e.Actor != domain.ActorWorkflow || e.WorkflowID != r.run.WorkflowID || e.ExecutionID != "run-1" || e.UserID != r.user.ID ||
			e.IP != "" || e.Details["node"] != "Apply files" || e.Details["workflow"] != "Deploy" {
			t.Errorf("activity: %+v", e)
		}
	}
	slices.Sort(seen)
	if got := strings.Join(seen, " "); got != "app.create infra.domain.created infra.volume.created table.create workflow.apply workflow.apply workflow.publish workflow.publish" {
		t.Errorf("activity: %s", got)
	}
}

// The name of a table is written as people like; it is one table all the same.
func TestRunAppliesATableOfAnyName(t *testing.T) {
	r := newRuns(t)
	const file = "table: Unit prices\ncolumns:\n  - {name: item, type: text}\n"
	r.want(t, "a.yaml table/unit_prices created", "a.yaml", file)
	r.want(t, "a.yaml table/unit_prices unchanged", "a.yaml", file)
}

// A step says what is wrong with a file, and changes nothing.
func TestRunRefusesFiles(t *testing.T) {
	r := newRuns(t)
	r.refused(t, "a.yaml: not valid YAML", "a.yaml", "kind: [")
	r.refused(t, "a.yaml: the file must start with workflow:, app:, table: or (infrastructure) kind:", "a.yaml", "- one\n- two\n")
	r.refused(t, "the files are empty", "a.yaml", "# nothing yet\n")
	r.refused(t, "a.yaml, document 2 (volume/data): a.yaml, document 1 describes it too; keep one of them", "a.yaml", "kind: volume\nname: data\n---\nkind: Volumes\nname: data\n")
	r.refused(t, "b.yaml (workflow/Tell the owner): a.yaml describes it too", "a.yaml", tellFlow, "b.yaml", tellFlow)
	r.refused(t, "the files describe more than 500 things", "a.yaml", strings.Repeat("kind: volume\nname: a\n---\n", 501))
	// A table is checked before another one is made.
	r.refused(t, `b.yaml (table/orders): "Unit price" is not a valid name`, "a.yaml", quotesTable, "b.yaml", "table: Orders\ncolumns:\n  - {name: Unit price, type: number}\n")
	r.refused(t, "b.yaml (table/quotes): a.yaml describes it too", "a.yaml", quotesTable, "b.yaml", strings.Replace(quotesTable, "quotes", "Quotes", 1))
	// Every file with a mistake is named at once, the right ones too are
	// left out, and the line is the one of the file.
	files := []string{
		"a.yaml", quotesTable + "---\nworkflow: Broken\nsteps:\n  - {name: Start, type: trigger.manual}\n  - {name: Odd, type: no.such}\n",
		"b.yaml", "kind: volume\nname: data\n---\nkind: volume\nname: cache\nsize: 10\n",
	}
	got, err := r.apply(false, files...)
	if err == nil || got != "" || !strings.Contains(err.Error(), "a.yaml, document 2 (workflow/Broken): line 8") || !strings.Contains(err.Error(), "b.yaml, document 2 (volume/cache): ") {
		t.Fatalf("two files with a mistake: %q %v", got, err)
	}
	for _, e := range r.restAudit(t, "") {
		if e.Via == "workflow" {
			t.Errorf("something changed: %+v", e)
		}
	}
	// A domain may lead to an app of the same files, not to one that is
	// nowhere.
	r.refused(t, "a.yaml (domain/quotes.example.com): ", "a.yaml", "kind: domain\nname: quotes.example.com\nto: app/quotes\n")
}

// A run does what the person it acts as may do at that moment, and no more.
func TestRunActsAsAPerson(t *testing.T) {
	r := newRuns(t)
	const volume, secret = "kind: volume\nname: data\n", "kind: secret\nname: shop-db\ndata: {password: made-up}\n"
	r.user = r.editorUser
	r.want(t, "a.yaml volume/data created", "a.yaml", volume)
	r.run.Secrets = []string{"shop-db"}
	r.refused(t, "a.yaml (secret/shop-db): not allowed: this step acts as ed@example.com, and only an owner or admin changes secrets", "a.yaml", secret)
	if err := r.st.UpsertMember(context.Background(), r.ws, r.user.ID, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	r.refused(t, "your role does not allow this action", "a.yaml", "kind: volume\nname: other\n")
	if err := r.st.RemoveMember(context.Background(), r.ws, r.user.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := r.apply(false, "a.yaml", "kind: volume\nname: other\n"); err == nil {
		t.Fatalf("someone who left changes the workspace: %s", got)
	}

	// Of an owner's secrets, the files get those the step names.
	r.user = r.ctlFixture.admin
	r.want(t, "a.yaml secret/shop-db created", "a.yaml", secret)
	const job = "kind: job\nname: report\nimage: test/report:1\nenv: {KEY: {secret: shop-db, key: password}}\n"
	r.run.Secrets = nil
	r.refused(t, "a.yaml (secret/shop-db): not allowed: the step does not let its files use the secret shop-db: name it there", "a.yaml", secret)
	r.refused(t, "a.yaml, document 2 (job/report): secrets: the step does not let its files use the secret shop-db: name it there", "a.yaml", volume+"---\n"+job)
	r.run.Secrets = []string{"shop-db"}
	r.want(t, "a.yaml job/report created", "a.yaml", job)
	r.run.Secrets = nil
	r.want(t, "a.yaml job/report updated", "a.yaml", strings.Replace(job, "report:1", "report:2", 1)) // it reads that one already
	// Also one that a workflow of the files declares.
	const keys = "workflow: Keys\nsteps:\n  - {name: Start, type: trigger.manual}\n  - name: Its secret\n    type: infra.secret\n    with:\n      resource: |\n        name: shop-key\n        generate: [password]\n"
	r.refused(t, "a.yaml (workflow/Keys): secrets: the step does not let its files use the secret shop-key", "a.yaml", keys)
	r.run.Secrets = []string{"shop-key"}
	r.want(t, "a.yaml workflow/Keys updated", "a.yaml", keys) // the workflow is there since, and was not published
	r.want(t, "a.yaml workflow/Keys unchanged", "a.yaml", keys)
	// In a run the assistant started, none.
	r.run.Secrets, r.run.Assistant = []string{"shop-db"}, true
	r.refused(t, "the assistant started this run", "a.yaml", secret)
	r.refused(t, "a.yaml (workflow/Tell the owner): the workflow \"Tell the owner\" would change, and a run the assistant started publishes no workflow", "a.yaml", tellFlow)
	r.want(t, "a.yaml volume/data unchanged", "a.yaml", volume)
}

// Files never change the workflow that is running them, one that called
// it, nor any that applies files; a person does.
func TestRunLeavesItsWorkflowsAlone(t *testing.T) {
	r := newRuns(t)
	caller := r.workflow(t, "Every push", "trigger.manual")
	r.workflow(t, "Another deploy", nodes.ApplyFiles)
	flow := func(name, step string) string {
		return "workflow: " + name + "\nsteps:\n  - {name: Start, type: trigger.manual}\n  - {name: Step, type: " + step + ", with: {volume: shop-code}}\n"
	}
	r.run.Callers = []string{caller.ID}
	r.refused(t, `a.yaml (workflow/Deploy): the workflow "Deploy" is running this step, and a workflow does not change itself`, "a.yaml", tellFlowNamed("Deploy"))
	r.refused(t, `the workflow "Every push" is running this step`, "a.yaml", tellFlowNamed("Every push"))
	r.refused(t, `the workflow "Another deploy" applies files too`, "a.yaml", tellFlowNamed("Another deploy"))
	r.refused(t, `the workflow "A new one" applies files too`, "a.yaml", flow("A new one", nodes.ApplyFiles))

	// By hand it is applied, and a file that changes nothing is accepted.
	own := flow("A new one", nodes.ApplyFiles)
	if _, err := ctl.Apply(context.Background(), ctl.NewInProcess(r.ws, r.api.InProcess(r.user, "ui")), []byte(own), true, false); err != nil {
		t.Fatal(err)
	}
	r.want(t, "a.yaml workflow/A new one unchanged", "a.yaml", own)
}

func tellFlowNamed(name string) string { return strings.Replace(tellFlow, "Tell the owner", name, 1) }

// A draft that is as the file but not what runs is published; one whose
// steps were only moved on the canvas is left alone.
func TestApplyPublishesWhatRuns(t *testing.T) {
	r := newRuns(t)
	ctx := context.Background()
	c := ctl.NewInProcess(r.ws, r.api.InProcess(r.user, "ui"))
	r.want(t, "a.yaml workflow/Tell the owner created", "a.yaml", tellFlow)
	changed := strings.Replace(tellFlow, `a: "1"`, `a: "2"`, 1)
	if res, err := ctl.Apply(ctx, c, []byte(changed), false, false); err != nil || res.Action != "updated" || res.Version != 0 {
		t.Fatalf("applied without publishing: %+v %v", res, err)
	}
	res, err := ctl.Apply(ctx, c, []byte(changed), true, true)
	if err != nil || res.Action != "updated" || !strings.Contains(res.Message, "unchanged, and would be published") || len(res.Changes) != 1 {
		t.Fatalf("what publishing would change: %+v %v", res, err)
	}
	r.want(t, "a.yaml workflow/Tell the owner updated", "a.yaml", changed)
	r.want(t, "a.yaml workflow/Tell the owner unchanged", "a.yaml", changed)

	names, _ := r.st.WorkflowNames(ctx, r.ws)
	id, _ := names.ID("Tell the owner")
	wf, err := r.st.Workflow(ctx, r.ws, id)
	if err != nil {
		t.Fatal(err)
	}
	moved := wf.Graph.Clone()
	moved.Nodes[0].Position.X += 40
	if _, err := r.st.SaveWorkflowGraph(ctx, wf.ID, wf.Revision, moved); err != nil {
		t.Fatal(err)
	}
	r.want(t, "a.yaml workflow/Tell the owner unchanged", "a.yaml", changed)
}
