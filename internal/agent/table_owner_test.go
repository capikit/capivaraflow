package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/store"
	"capivaraflow/internal/userdata"
)

// office is a workspace where other work keeps its rows, and the run of an
// assistant asked for something new.
type office struct {
	*run
	st    *store.Store
	rates domain.Workflow // fills the table "rates"
}

func newOffice(t *testing.T) *office {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db")+"?_pragma=journal_mode(WAL)")
	must(err)
	t.Cleanup(func() { st.Close() })
	_, err = st.Migrate(ctx)
	must(err)
	u := &domain.User{Email: "a@example.test", Name: "A", PasswordHash: "x"}
	ws, err := st.Bootstrap(ctx, u, "W")
	must(err)
	main, err := st.DefaultProject(ctx, ws.ID)
	must(err)
	shop := &domain.Project{WorkspaceID: ws.ID, Name: "Shop"}
	must(st.CreateProject(ctx, shop))

	data := userdata.New(t.TempDir())
	t.Cleanup(func() { data.Close() })
	for name, project := range map[string]string{"rates": main.ID, "rates_2": main.ID, "contacts": main.ID, "clients": shop.ID, "empty": shop.ID, "loose": ""} {
		_, err := data.CreateTableAt(ctx, ws.ID, name, []userdata.Column{{Name: "coin", Type: userdata.Text}, {Name: "bid", Type: userdata.Number}}, userdata.Place{ProjectID: project})
		must(err)
		if name != "empty" {
			_, err = data.Insert(ctx, ws.ID, name, []map[string]any{{"coin": "USD", "bid": 5.1}, {"coin": "EUR", "bid": 6}})
			must(err)
		}
	}
	flow := func(name string, steps ...domain.Node) domain.Workflow {
		w := &domain.Workflow{WorkspaceID: ws.ID, ProjectID: main.ID, Name: name, CreatedBy: u.ID}
		must(st.CreateWorkflow(ctx, w))
		_, err := st.SaveWorkflowGraph(ctx, w.ID, w.Revision, domain.Graph{Nodes: steps})
		must(err)
		return *w
	}
	step := func(name, typ, table string) domain.Node {
		return domain.Node{ID: name, Name: name, Type: typ, Params: map[string]any{"table": table}}
	}
	// More kinds of steps than a list of workflows shows, the table's last.
	rates := flow("Rates panel", step("a", "trigger.schedule", ""), step("b", "http.request", ""), step("c", "core.set", ""),
		step("d", "core.if", ""), step("e", "core.sort", ""), step("f", "core.limit", ""), step("g", "table.insert", "rates"))
	flow("Reader", step("a", "trigger.manual", ""), step("b", "table.query", "clients"))
	_, err = st.SaveApp(ctx, domain.App{WorkspaceID: ws.ID, ProjectID: main.ID, Name: "Contact us", Slug: "contact-us", Access: domain.AppInternal,
		Pages: []domain.AppPage{{Title: "Home", Sections: []domain.AppSection{{Blocks: []domain.AppBlock{{Type: "form", W: 6, H: 4, Props: map[string]any{"table": "contacts"}}}}}}}})
	must(err)

	mine := flow("Untitled")
	conv, err := st.ConversationForWorkflow(ctx, mine, u.ID)
	must(err)
	a := &Agent{store: st, bus: eventbus.New(), asks: map[string]*interaction{}, data: data}
	return &office{st: st, rates: rates, run: &run{a: a, ctx: ctx, wsID: ws.ID, wfID: mine.ID, user: *u, conv: conv, opts: Options{Mode: domain.AgentAuto}}}
}

// happened puts a call and its result in the conversation.
func (o *office) happened(t *testing.T, tool, input, result string, failed bool) {
	t.Helper()
	o.say(t, "assistant", llm.Part{Type: "tool_call", ID: "c", Name: tool, Input: json.RawMessage(input)})
	o.say(t, "user", llm.Part{Type: "tool_result", ID: "c", Name: tool, Content: result, IsError: failed})
}

func (o *office) say(t *testing.T, role string, p llm.Part) {
	t.Helper()
	b, _ := json.Marshal([]llm.Part{p})
	if err := o.st.AddMessage(context.Background(), &domain.Message{ConversationID: o.conv.ID, Role: role, Parts: b}); err != nil {
		t.Fatal(err)
	}
}

// New work that picks the name of a table other work fills does not write in
// it, unless the person means that table.
func TestNewWorkStaysOutOfTheTablesOfOthers(t *testing.T) {
	o := newOffice(t)
	project := o.flowProject()
	for name, c := range map[string]struct {
		request, table string
		more           bool   // it adds rows, instead of changing the ones there
		want           string // "" when it may write there
	}{
		"a name of its own":                {"Follow the dollar", "dollar", true, ""},
		"one another workflow fills":       {"Follow the exchange rates of the day", "rates", true, `the table "rates" belongs to other work: the workflow "Rates panel" fills it (2 rows; columns coin, bid)`},
		"a name that is free":              {"Follow the exchange rates", "rates", true, `"rates_3" is free`},
		"one an app fills":                 {"Keep the contacts", "contacts", true, `the app "Contact us" fills it`},
		"one of another project":           {"Register the clients", "clients", true, "it is in another project (2 rows"},
		"nothing in it yet":                {"Go", "empty", true, ""},
		"in no project, filled by nobody":  {"Go", "loose", true, ""},
		"the person names the table":       {"Put them in the table rates", "rates", true, ""},
		"in another language, and order":   {"Guarde tudo na planilha de clients, por favor", "clients", true, ""},
		"in quotes":                        {`Keep them in "rates"`, "rates", true, ""},
		"far from the word table":          {"I want a table with the month, the year, the person and all the rates of the day", "rates", true, "belongs to other work"},
		"a name no sentence has by chance": {"Use rates_2 for it", "rates_2", true, ""},
		"rows the person speaks of":        {"Mark the contact as answered", "contacts", false, ""},
		"rows nobody spoke of":             {"Clean everything up", "contacts", false, "belongs to other work"},
		"chosen when it runs":              {"Go", "{{ $json.table }}", true, ""},
	} {
		o.request = c.request
		got := o.othersTable(c.table, project, c.more)
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// What the conversation made is its own, however it made it.
func TestWhatAConversationMadeIsItsOwn(t *testing.T) {
	form := `{"app": {"name": "Rates", "pages": [{"title": "Home", "blocks": [{"type": "form", "props": {"table": "rates"}}, {"type": "form", "table": "other"}]}]}}`
	for name, c := range map[string]struct {
		before func(*testing.T, *office)
		mine   bool
	}{
		"nothing": {func(*testing.T, *office) {}, false},
		"the table": {func(t *testing.T, o *office) {
			o.happened(t, "create_table", `{"name":"rates"}`, `{"created":"rates","columns":[]}`, false)
		}, true},
		"a table it could not make": {func(t *testing.T, o *office) {
			o.happened(t, "create_table", `{"name":"rates"}`, `{"created":"rates"}`, true)
		}, false},
		"the workflow that fills it": {func(t *testing.T, o *office) {
			o.happened(t, "create_workflow", `{"name":"Rates panel"}`, `{"id":"`+o.rates.ID+`"}`, false)
		}, true},
		"a form that fills it": {func(t *testing.T, o *office) { o.happened(t, "save_app", form, `{"id":"x"}`, false) }, true},
		"a question about it, answered": {func(t *testing.T, o *office) {
			o.happened(t, "ask_user", `{"questions":[{"id":"t","question":"Keep them in the table \"rates\", which Rates panel fills?"}]}`, `{"answers":{"t":"yes"}}`, false)
		}, true},
		"a question about it, skipped": {func(t *testing.T, o *office) {
			o.happened(t, "ask_user", `{"questions":[{"id":"t","question":"Keep them in the table \"rates\"?"}]}`, `{"skipped":true}`, false)
		}, false},
		"the workflow, changed in this turn": {func(_ *testing.T, o *office) {
			o.did = &turnWork{}
			o.did.changing(o.rates)
		}, true},
		"steps that write there already": {func(t *testing.T, o *office) {
			if _, err := o.st.SaveWorkflowGraph(o.ctx, o.wfID, 1, domain.Graph{Nodes: []domain.Node{{ID: "k", Name: "Keep", Type: "table.insert", Params: map[string]any{"table": "rates"}}}}); err != nil {
				t.Fatal(err)
			}
		}, true},
		"something that cannot be read": {func(t *testing.T, o *office) {
			if err := o.st.AddMessage(o.ctx, &domain.Message{ConversationID: o.conv.ID, Role: "user", Parts: json.RawMessage(`[{"type": 3}]`)}); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOffice(t)
			o.request = "Follow the dollar"
			c.before(t, o)
			if got := o.othersTable("rates", "", true); (got == "") != c.mine {
				t.Errorf("said %q", got)
			}
		})
	}

	// An app it saved in this turn may fill a table of its own.
	o := newOffice(t)
	app, err := o.st.App(o.ctx, o.wsID, "contact-us")
	if err != nil {
		t.Fatal(err)
	}
	if o.did = (&turnWork{apps: []string{app.ID}}); o.othersTable("contacts", "", true) != "" {
		t.Error("the app of this turn is taken for another's")
	}
	// Forms it had already keep their table; a new one does not take another's.
	if err := o.othersForms(app, []string{"contacts"}); err != nil {
		t.Error(err)
	}
	o.did = nil
	if err := o.othersForms(app, nil); err == nil || !strings.Contains(err.Error(), `nothing was saved: a form writes to a table that is not of this app: the table "contacts"`) {
		t.Errorf("a form on another's table: %v", err)
	}

	// Without tables on the server there is nothing to look at.
	if o.a.data = nil; o.othersTable("rates", "", true) != "" {
		t.Error("no tables, and still a word about one")
	}
}

// Making a table that is there: another's is left alone, one's own is used.
func TestATableThatIsThereAlready(t *testing.T) {
	o := newOffice(t)
	make := func(name string) string {
		_, err := o.createTable(map[string]any{"name": name, "columns": []any{map[string]any{"name": "bid", "type": "number"}}})
		if err == nil {
			return ""
		}
		return err.Error()
	}
	if got := make("rates"); !strings.Contains(got, `nothing was created: the table "rates" belongs to other work`) {
		t.Errorf("another's: %q", got)
	}
	if got := make("loose"); !strings.Contains(got, `the table "loose" is there already, with 2 rows and the columns coin, bid: use it as it is`) {
		t.Errorf("one that is there: %q", got)
	}
	if got := make("dollar"); got != "" {
		t.Errorf("a new one: %q", got)
	}
}

// A chart over time needs a row for each moment: a step that keeps only the
// latest of each, by its key, leaves it a single point.
func TestAChartOverTimeNeedsItsHistory(t *testing.T) {
	upsert := func(table, key string) domain.Node {
		return domain.Node{ID: "k", Name: "Keep the latest", Type: "table.upsert", Params: map[string]any{"table": table, "key": key}}
	}
	off := upsert("dollar", "coin")
	off.Disabled = true
	insert := domain.Node{ID: "i", Name: "Add", Type: "table.insert", Params: map[string]any{"table": "dollar"}}
	chart := func(x string) domain.AppBlock {
		return domain.AppBlock{Type: "chart", Props: map[string]any{"table": "Dollar", "x": x, "y": "bid"}}
	}
	for name, c := range map[string]struct {
		steps  []domain.Node
		blocks []domain.AppBlock
		want   bool
	}{
		"one row for each coin":     {[]domain.Node{upsert("dollar", "coin")}, []domain.AppBlock{chart("created_at")}, true},
		"by its own date":           {[]domain.Node{upsert("dollar", "coin")}, []domain.AppBlock{chart("day")}, true},
		"a number with its line":    {[]domain.Node{upsert("dollar", "coin")}, []domain.AppBlock{{Type: "stat", Props: map[string]any{"table": "dollar", "op": "last", "column": "bid", "spark": true}}}, true},
		"the day is in the key":     {[]domain.Node{upsert("dollar", "coin, day")}, []domain.AppBlock{chart("day")}, false},
		"compared by coin":          {[]domain.Node{upsert("dollar", "coin")}, []domain.AppBlock{chart("coin")}, false},
		"a row at each run":         {[]domain.Node{insert}, []domain.AppBlock{chart("created_at")}, false},
		"both":                      {[]domain.Node{upsert("dollar", "coin"), insert}, []domain.AppBlock{chart("created_at")}, false},
		"a step that is off":        {[]domain.Node{off}, []domain.AppBlock{chart("created_at")}, false},
		"what a form fills":         {[]domain.Node{upsert("dollar", "coin")}, []domain.AppBlock{chart("created_at"), {Type: "form", Props: map[string]any{"table": "dollar"}}}, false},
		"a table that is not there": {[]domain.Node{upsert("gone", "coin")}, []domain.AppBlock{{Type: "chart", Props: map[string]any{"table": "gone", "x": "created_at"}}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOffice(t)
			if _, err := o.a.data.CreateTable(o.ctx, o.wsID, "dollar", []userdata.Column{{Name: "coin", Type: userdata.Text}, {Name: "bid", Type: userdata.Number}, {Name: "day", Type: userdata.Date}}); err != nil {
				t.Fatal(err)
			}
			if _, err := o.st.SaveWorkflowGraph(o.ctx, o.wfID, 1, domain.Graph{Nodes: c.steps}); err != nil {
				t.Fatal(err)
			}
			got := strings.Join(o.appTrouble(domain.App{Pages: []domain.AppPage{{Title: "Home", Sections: []domain.AppSection{{Blocks: c.blocks}}}}}), "\n")
			if said := strings.Contains(got, `"Keep the latest" replaces the row with the same coin in the table dollar each time it runs`); said != c.want {
				t.Errorf("said %q", got)
			}
		})
	}
}
