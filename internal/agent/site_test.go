package agent_test

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
)

// stalling answers the first call with half an answer that then stops
// coming, and the calls after it from the script.
type stalling struct {
	scripted
	stalls int
	mute   int
}

func (s *stalling) Get(context.Context, string, string) (llm.Provider, llm.Info, error) {
	return s, llm.Info{ID: "fake", Kind: "fake", Name: "Fake"}, nil
}

func (s *stalling) Stream(ctx context.Context, req llm.Request, on func(llm.Event)) (*llm.Response, error) {
	s.mu.Lock()
	left := s.stalls
	s.stalls--
	s.mu.Unlock()
	s.mu.Lock()
	mute := s.mute
	s.mute--
	s.mu.Unlock()
	if mute > 0 {
		return nil, &llm.SilentError{Provider: "fake", After: 0}
	}
	if left > 0 {
		on(llm.Event{Type: "text_delta", Text: "half an ans"})
		return nil, &llm.StallError{Provider: "fake", After: 0}
	}
	return s.scripted.Stream(ctx, req, on)
}

// An answer that stops half way is asked again and the turn goes on; one
// that keeps stalling ends the turn with the reason.
func TestStalledAnswerIsAskedAgain(t *testing.T) {
	f := setup(t)
	model := &stalling{stalls: 2, scripted: scripted{turns: []llm.Message{{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: "whole answer"}}}}}}
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	if _, err := ag.Send(*f.u, *f.wf, f.conv, "build it", agent.Options{Mode: domain.AgentPlan}); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)
	msgs, err := f.st.Messages(context.Background(), f.conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || !strings.Contains(string(msgs[1].Parts), "whole answer") || strings.Contains(string(msgs[1].Parts), "half an ans") {
		t.Fatalf("messages: %d, last %s", len(msgs), msgs[len(msgs)-1].Parts)
	}

	model = &stalling{stalls: 10}
	ag = agent.New(f.st, f.eng, model, f.bus, f.log)
	if _, err := ag.Send(*f.u, *f.wf, f.conv, "again", agent.Options{Mode: domain.AgentPlan}); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)
	turns, err := f.st.AgentTurns(context.Background(), f.conv.ID, 1)
	if err != nil || len(turns) != 1 || !strings.Contains(turns[0].Error, "stopped coming") {
		t.Fatalf("a turn that keeps stalling: %+v (%v)", turns, err)
	}
}

// A step no model began to answer is asked again; a provider that stays
// silent ends the turn with the reason.
func TestSilentProviderIsAskedAgain(t *testing.T) {
	f := setup(t)
	model := &stalling{mute: 2, scripted: scripted{turns: []llm.Message{{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: "at last"}}}}}}
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	if _, err := ag.Send(*f.u, *f.wf, f.conv, "build it", agent.Options{Mode: domain.AgentPlan}); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)
	msgs, err := f.st.Messages(context.Background(), f.conv.ID)
	if err != nil || len(msgs) != 2 || !strings.Contains(string(msgs[1].Parts), "at last") {
		t.Fatalf("messages: %d (%v)", len(msgs), err)
	}

	model = &stalling{mute: 10}
	ag = agent.New(f.st, f.eng, model, f.bus, f.log)
	if _, err := ag.Send(*f.u, *f.wf, f.conv, "again", agent.Options{Mode: domain.AgentPlan}); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)
	turns, err := f.st.AgentTurns(context.Background(), f.conv.ID, 1)
	if err != nil || len(turns) != 1 || !strings.Contains(turns[0].Error, "no answer") {
		t.Fatalf("a provider that stays silent: %+v (%v)", turns, err)
	}
}

// Somebody who wants a word of "the documentation" changed means the site they
// read, and the guide the assistant reads has other words: it is told where
// the site's own are.
func TestTheGuideSaysWhereItsSiteIs(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	read := func() map[string]string {
		t.Helper()
		conv, err := f.st.ConversationForWorkspace(ctx, f.ws.ID, f.u.ID)
		if err != nil {
			t.Fatal(err)
		}
		f.conv = conv
		return converse(t, f, &scripted{turns: []llm.Message{calls(call("list", "product_docs", map[string]any{}), call("triggers", "product_docs", map[string]any{"page": "triggers"}),
			call("cli", "product_docs", map[string]any{"page": "cli"}), call("backups", "product_docs", map[string]any{"page": "backups"})), say("Read.")}}, "Change a word of the documentation")
	}
	for id, out := range read() {
		if strings.Contains(out, `"site"`) {
			t.Errorf("%s names a site in a workspace without one: %s", id, out)
		}
	}
	written := func(title, path, from string) domain.AppPage {
		return domain.AppPage{Title: title, Path: path, Source: from, Sections: []domain.AppSection{{Blocks: []domain.AppBlock{{ID: path + "text", Type: "text", W: 12, H: 3, Props: map[string]any{"text": title}}}}}}
	}
	if _, err := f.st.SaveApp(ctx, domain.App{WorkspaceID: f.ws.ID, Name: "Nossa ajuda", Slug: "ajuda", Access: domain.AppInternal, CreatedBy: f.u.ID,
		Pages: []domain.AppPage{written("Início", "", ""), written("Quando um fluxo começa", "quando-comeca", "guide/triggers pt-BR 0123456789 0123456789"), written("O comando capi", "o-comando", "guide/cli pt-BR 0123456789 0123456789")}}); err != nil {
		t.Fatal(err)
	}
	got := read()
	for id, want := range map[string]string{
		"list":     `the app \"Nossa ajuda\", made from this guide: get_app {app: \"ajuda\"`,
		"triggers": `the app \"Nossa ajuda\", whose page \"Quando um fluxo começa\" was written from this one: get_app {app: \"ajuda\", page: \"/quando-comeca\"}, then save_app_page`,
		"cli":      `page: \"/o-comando\"`, // a long page, which gives its sections first
	} {
		if !strings.Contains(got[id], want) {
			t.Errorf("%s does not say %s: %s", id, want, got[id])
		}
	}
	if strings.Contains(got["backups"], `"site"`) {
		t.Errorf("a page the site does not have: %s", got["backups"])
	}
}

func page(title, path, text string) map[string]any {
	return map[string]any{"title": title, "path": path, "blocks": []any{
		map[string]any{"type": "heading", "w": 12, "h": 2, "props": map[string]any{"text": title}},
		map[string]any{"type": "text", "y": 2, "w": 12, "h": 6, "props": map[string]any{"text": text}}}}
}

// The workspace assistant reads the documentation that comes with the
// server, makes a project and puts an app in it.
func TestDocsAndProjectsTools(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	conv, err := f.st.ConversationForWorkspace(ctx, f.ws.ID, f.u.ID)
	if err != nil {
		t.Fatal(err)
	}
	app := map[string]any{"name": "Guide", "slug": "guide", "access": "public", "pages": []any{map[string]any{"title": "Home", "path": "",
		"blocks": []any{map[string]any{"type": "text", "x": 0, "y": 0, "w": 12, "h": 3, "props": map[string]any{"text": "hello"}}}}}}
	f.u.Locale = "pt-BR" // the guide says the names on their screen
	model := &scripted{turns: []llm.Message{
		{Role: "assistant", Parts: []llm.Part{
			call("d1", "product_docs", map[string]any{}),
			call("d2", "product_docs", map[string]any{"page": "reference/cli.md", "part": 2}),
			call("d3", "product_docs", map[string]any{"page": "nope"}),
			call("d4", "product_docs", map[string]any{"page": "vision", "part": 99}),
			call("d5", "product_docs", map[string]any{"page": "reference/cli"}),
			call("d6", "product_docs", map[string]any{"page": "cli", "section": "no such heading"}),
			call("d7", "product_docs", map[string]any{"page": "security-review", "section": "what ci checks"}),
			call("d8", "product_docs", map[string]any{"page": "guide/first-steps"}),
		}},
		{Role: "assistant", Parts: []llm.Part{call("p1", "create_project", map[string]any{"name": "Docs", "description": "the guide"})}},
		{Role: "assistant", Parts: []llm.Part{
			call("p2", "create_project", map[string]any{"name": "docs"}),
			call("p3", "create_project", map[string]any{"name": ""}),
			call("a1", "save_app", map[string]any{"app": app, "project": "Nowhere"}),
		}},
		{Role: "assistant", Parts: []llm.Part{call("a0", "save_app", map[string]any{"app": app, "project": "Docs"})}}, // answered with the guide
		{Role: "assistant", Parts: []llm.Part{call("a2", "save_app", map[string]any{"app": app, "project": "Docs"})}},
		{Role: "assistant", Parts: []llm.Part{call("a3", "save_app", map[string]any{"app": app}), call("l1", "list_projects", map[string]any{})}},
		{Role: "assistant", Parts: []llm.Part{
			call("g1", "save_app_page", map[string]any{"app": "guide", "page": page("Setup", "/setup", `Read [home](/).\n\n## First steps\n\nGo.`)}),
			call("g2", "save_app_page", map[string]any{"app": "guide", "page": page("Usage", "usage", "See [steps](/setup#first-steps) and [none](/nowhere).")}),
			call("g3", "save_app_page", map[string]any{"app": "guide", "page": page("Setup again", "setup", "## First steps\n\nAgain.")}),
			call("g4", "save_app_page", map[string]any{"app": "no-such-app", "page": page("X", "x", "x")}),
			call("g5", "save_app_page", map[string]any{"app": "guide", "page": map[string]any{"title": "Empty", "path": "empty"}}),
			call("g8", "save_app_page", map[string]any{"app": "guide", "page": map[string]any{"title": "Blank", "path": "blank", "blocks": []any{map[string]any{"type": "text"}}}}),
			call("g6", "save_app_page", map[string]any{"app": "guide", "page": map[string]any{"path": "untitled"}}),
			call("g7", "save_app_page", map[string]any{"app": "guide", "page": map[string]any{"title": 7}}),
		}},
	}}
	events, cancel := f.bus.Subscribe(eventbus.ConversationTopic(conv.ID))
	defer cancel()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	if _, err := ag.Send(*f.u, domain.Workflow{WorkspaceID: f.ws.ID}, conv, "write the guide", agent.Options{Mode: domain.AgentAuto}); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)
	msgs, err := f.st.Messages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, m := range msgs {
		all.WriteString(string(m.Parts) + "\n")
	}
	got := all.String()
	for _, want := range []string{`reference/infrastructure: `, `\"parts\":`, `There is no page \\\"nope\\\"`, `has `, `\"sections\":[`, `has no section`, `check-private`, `first-steps: First steps. `, `press **Entrar**`, `\"created\":true`, `\"existed\":true`,
		`no project \"Nowhere\"`, `nothing was saved yet`, `leads nowhere: no page has the path /nowhere`, `save_app creates it with its first page`, `has no blocks`, `give it a title`, `block without text`, `\"saved\":\"guide\"`, `\"apps\":1`} {
		if !strings.Contains(got, want) {
			t.Errorf("the conversation lacks %s", want)
		}
	}
	projects, err := f.st.ListProjects(ctx, f.ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	docs := ""
	for _, p := range projects {
		if p.Name == "Docs" {
			docs = p.ID
		}
	}
	saved, err := f.st.App(ctx, f.ws.ID, "guide")
	paths := map[string]string{}
	for _, p := range saved.Pages {
		paths[p.Path] = p.Title
	}
	if len(saved.Pages) != 3 || paths["usage"] != "Usage" || !strings.HasPrefix(paths["setup"], "Setup") {
		t.Fatalf("pages %v: calls of one answer must not lose each other's page", paths)
	}
	if err != nil || docs == "" || saved.ProjectID != docs {
		t.Fatalf("app in project %q, want Docs %q (%v)", saved.ProjectID, docs, err)
	}
	// Every page was saved apart; for whoever asked, it was one change.
	versions, err := f.st.AppVersions(ctx, saved.ID)
	if err != nil || len(versions) != 1 || versions[0].Source != domain.RevisionAssistant || versions[0].Actor != f.u.ID || len(versions[0].Changes.Added) != 3 {
		t.Fatalf("versions of what the assistant built in one go: %+v (%v)", versions, err)
	}
}
