package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/docs"
	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/mdpage"
	"capivaraflow/internal/mdpage/mdpagetest"
)

// translating is a model that writes pages in a made-up language when it is
// asked for one, and otherwise answers what its turns say.
type translating struct {
	scripted
	mu     sync.Mutex
	pages  int    // how many requests for a page it had
	last   string // the last of them
	spoil  func(n int, page string) (string, error)
	indexs int
}

func (m *translating) Get(ctx context.Context, a, b string) (llm.Provider, llm.Info, error) {
	_, info, err := m.scripted.Get(ctx, a, b)
	return m, info, err
}

func (m *translating) Stream(ctx context.Context, req llm.Request, on func(llm.Event)) (*llm.Response, error) {
	say := func(s string) (*llm.Response, error) {
		return &llm.Response{Message: llm.Message{Role: "assistant", Parts: []llm.Part{{Type: "text", Text: s}}}, StopReason: "end_turn"}, nil
	}
	switch {
	case strings.HasPrefix(req.System, "You translate the index"):
		m.mu.Lock()
		m.indexs++
		m.mu.Unlock()
		var in map[string]any
		if err := json.Unmarshal([]byte(req.Messages[0].Text()), &in); err != nil {
			return nil, err
		}
		b, _ := json.Marshal(inOther(in))
		return say(string(b))
	case strings.HasPrefix(req.System, "You are a careful"):
		return say("[]")
	case strings.HasPrefix(req.System, "You translate the pages"):
		m.mu.Lock()
		m.pages++
		n := m.pages
		m.last = req.Messages[0].Text()
		m.mu.Unlock()
		_, rest, _ := strings.Cut(req.Messages[0].Text(), ":\n\n")
		source, _, _ := strings.Cut(rest, "\n\nWrite it in ")
		page := mdpagetest.Other(source)
		if m.spoil != nil {
			var err error
			if page, err = m.spoil(n, page); err != nil {
				return nil, err
			}
		}
		return say(page)
	}
	return m.scripted.Stream(ctx, req, on)
}

// inOther writes the values of an index in the made-up language.
func inOther(v any) any {
	switch v := v.(type) {
	case string:
		return mdpagetest.Other(v)
	case map[string]any:
		for k := range v {
			v[k] = inOther(v[k])
		}
	}
	return v
}

// ask sends a message to the workspace's assistant and waits for the turn.
func (f *fixture) ask(t *testing.T, model llm.Provider, message string) string {
	t.Helper()
	ctx := context.Background()
	conv, err := f.st.ConversationForWorkspace(ctx, f.ws.ID, f.u.ID)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := f.st.Messages(ctx, conv.ID)
	ag := agent.New(f.st, f.eng, model.(agent.Providers), f.bus, f.log)
	done := make(chan error, 1)
	if _, err := ag.Send(*f.u, domain.Workflow{WorkspaceID: f.ws.ID}, conv, message, agent.Options{Mode: domain.AgentAuto, OnDone: func(err error) { done <- err }}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Minute): // the race detector makes a whole site take a while
		t.Fatal("the turn did not end")
	}
	msgs, err := f.st.Messages(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, m := range msgs[len(before):] {
		out.WriteString(string(m.Parts) + "\n")
	}
	return out.String()
}

func turn(parts ...llm.Part) llm.Message { return llm.Message{Role: "assistant", Parts: parts} }

func site(args map[string]any) llm.Message {
	in := map[string]any{"name": "Guia do capivaraflow", "language": "pt-BR"}
	for k, v := range args {
		in[k] = v
	}
	return turn(call("w", "write_site", in))
}

// One call writes every page of the guide in another language, each in its
// group and in order, with links and pictures that lead somewhere.
func TestWriteSite(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	const asks = "Faça um site com a documentação e publique para qualquer pessoa ver"
	model := &translating{scripted: scripted{turns: []llm.Message{
		site(map[string]any{"access": "public"}),
		site(map[string]any{"access": "public", "publicBecause": "publique para qualquer pessoa ver"}),
	}}}
	said := f.ask(t, model, asks)
	if !strings.Contains(said, "nothing was written: opening the site") || !strings.Contains(said, "The site is whole") {
		t.Fatalf("the answers: %s", said)
	}
	a, err := f.st.App(ctx, f.ws.ID, "guia-do-capivaraflow")
	if err != nil {
		t.Fatal(err)
	}
	guide := docs.GuidePages()
	if a.Access != domain.AppPublic || a.Theme.Layout != "docs" || a.Icon != "/icon-192.png" || a.Description == "" || len(a.Pages) != len(guide)+1 || model.indexs != 1 {
		t.Fatalf("access %s, layout %s, %d pages of %d, %d requests for the index", a.Access, a.Theme.Layout, len(a.Pages), len(guide)+1, model.indexs)
	}
	home := a.Pages[0]
	if home.Path != "" || home.Title != "Homeez" || home.AllBlocks()[0].Type != "heading" || home.AllBlocks()[len(home.AllBlocks())-1].Type != "pages" {
		t.Fatalf("the first page: %+v", home)
	}
	for i, g := range guide {
		p := a.Pages[i+1]
		if p.Title != mdpagetest.Words(g.Title) || p.Group != mdpagetest.Words(g.Group) || p.Summary == "" || p.Path != domain.SlugOf(p.Title) {
			t.Errorf("page %d: %q in %q at /%s", i, p.Title, p.Group, p.Path)
		}
		text, _ := p.AllBlocks()[0].Props["text"].(string)
		if !strings.HasPrefix(text, "# "+p.Title+"\n") || strings.Contains(text, ".md)") || strings.Contains(text, ".md#") || strings.Contains(text, "static/guide") {
			t.Errorf("%s: its title or its links: %.200s", g.Name, text)
		}
	}
	if notes := domain.AppNotes(a); len(notes) > 0 {
		t.Errorf("what is wrong with it: %s", strings.Join(notes, "\n"))
	}

	// Again: nothing to do. A page changed by hand is left, unless it is named.
	pages := model.pages
	at := slices.IndexFunc(a.Pages, func(p domain.AppPage) bool { return p.Title == mdpagetest.Words("Tables") })
	a.Pages[at].AllBlocks()[0].Props["text"] = "# Tabelas\n\nMinhas palavras."
	if _, err := f.st.SaveApp(ctx, a); err != nil {
		t.Fatal(err)
	}
	model.turns = []llm.Message{site(nil)}
	if said := f.ask(t, model, "de novo"); model.pages != pages || !strings.Contains(said, "nothing had to be written") || !strings.Contains(said, `\"changedByHand\":[\"Tablesez\"]`) {
		t.Fatalf("%d requests more: %s", model.pages-pages, said)
	}
	model.turns = []llm.Message{site(map[string]any{"rewrite": []any{"/" + a.Pages[at].Path}})}
	f.ask(t, model, "refaça a de tabelas")
	b, _ := f.st.App(ctx, f.ws.ID, a.Slug)
	if text := b.Pages[at].AllBlocks()[0].Props["text"].(string); model.pages == pages || strings.Contains(text, "Minhas") || b.Pages[at].Path != a.Pages[at].Path || b.Access != domain.AppPublic {
		t.Fatalf("written again: %d requests, %.80s", model.pages-pages, text)
	}

	// What changed in the guide is written again, and only that.
	pages = model.pages
	mark := strings.Fields(b.Pages[at].Source)
	mark[2] = "0000000000"
	b.Pages[at].Source = strings.Join(mark, " ")
	if _, err := f.st.SaveApp(ctx, b); err != nil {
		t.Fatal(err)
	}
	// A second call of the same turn still says it: the answer of the first may
	// not have arrived.
	model.turns = []llm.Message{site(nil), site(nil)}
	if said := f.ask(t, model, "atualize"); model.pages == pages || model.pages > pages+3 || strings.Count(said, `\"written\":1,\"writtenPages\":[\"`+b.Pages[at].Title+`\"]`) != 2 ||
		strings.Count(said, "counts every call of this turn") != 1 {
		t.Fatalf("%d requests: %s", model.pages-pages, said)
	}

	// And of that page only the section that changed, beside what it said.
	pages = model.pages
	c, _ := f.st.App(ctx, f.ws.ID, a.Slug)
	whole := c.Pages[at].Source
	mark = strings.Fields(whole)
	if len(mark) != 5 {
		t.Fatalf("the page says it was written from %v", mark)
	}
	mark[2], mark[4] = "0000000000", mark[4][:6]+"000000"+mark[4][12:]
	c.Pages[at].Source = strings.Join(mark, " ")
	if _, err := f.st.SaveApp(ctx, c); err != nil {
		t.Fatal(err)
	}
	model.turns = []llm.Message{site(nil)}
	said = f.ask(t, model, "atualize")
	d, _ := f.st.App(ctx, f.ws.ID, a.Slug)
	second, _, _ := strings.Cut(mdpage.Sections(d.Pages[at].AllBlocks()[0].Props["text"].(string))[1], "\n")
	if named, _ := json.Marshal(map[string]any{"page": d.Pages[at].Title, "written": []string{strings.TrimLeft(second, "# ")}}); !strings.Contains(strings.ReplaceAll(said, `\"`, `"`), `"sections":[`+string(named)+`]`) {
		t.Errorf("which section was written: %s, not %s", said, named)
	}
	if model.pages != pages+1 || !strings.Contains(said, "In 1 of the written pages only the sections that changed in the guide were written") || !strings.Contains(model.last, "from an earlier text of the same section") ||
		d.Pages[at].Source != whole || d.Pages[at].AllBlocks()[0].Props["text"] != c.Pages[at].AllBlocks()[0].Props["text"] {
		t.Fatalf("%d requests, the last: %s", model.pages-pages, model.last)
	}
}

// When a heading gets another name, the links to it go along: those of its own
// page, of a page that is not written again, and of what stayed as it was in
// one that is written in the same call.
func TestLinksFollowAHeading(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	model := &translating{scripted: scripted{turns: []llm.Message{site(nil)}}}
	f.ask(t, model, "um site com a documentação")
	a, err := f.st.App(ctx, f.ws.ID, "guia-do-capivaraflow")
	if err != nil {
		t.Fatal(err)
	}
	const heading = "Connect your e-mail"
	page := func(a domain.App, name string) *domain.AppPage {
		return &a.Pages[slices.IndexFunc(a.Pages, func(p domain.AppPage) bool { return strings.HasPrefix(p.Source, "guide/"+name+" ") })]
	}
	text := func(a domain.App, name string) string {
		return page(a, name).AllBlocks()[0].Props["text"].(string)
	}
	changed := func(name string, section func(s string) bool) {
		source, err := docs.GuideFile(name + ".md")
		if err != nil {
			t.Fatal(err)
		}
		p, at := page(a, name), 6*slices.IndexFunc(mdpage.Sections(strings.TrimSpace(string(source))), section)
		mark := strings.Fields(p.Source)
		mark[2], mark[4] = "0000000000", mark[4][:at]+"000000"+mark[4][at+6:]
		p.Source = strings.Join(mark, " ")
	}
	changed("connections", func(s string) bool { return strings.HasPrefix(s, "## "+heading) })
	changed("first-automation", func(s string) bool { return strings.HasPrefix(s, "# ") })
	if a, err = f.st.SaveApp(ctx, a); err != nil {
		t.Fatal(err)
	}
	was := mdpagetest.Words(heading)
	model.spoil = func(_ int, page string) (string, error) {
		if !strings.Contains(page, "## "+was) {
			time.Sleep(300 * time.Millisecond) // saved after the page it links to
		}
		return strings.Replace(page, "## "+was, "## "+was+" Now", 1), nil
	}
	pages := model.pages
	model.turns = []llm.Message{site(nil)}
	said := f.ask(t, model, "atualize")
	b, _ := f.st.App(ctx, f.ws.ID, a.Slug)
	if model.pages != pages+2 || !strings.Contains(said, "In 2 of the written pages only the sections that changed") {
		t.Fatalf("%d requests: %s", model.pages-pages, said)
	}
	for _, name := range []string{"connections", "first-automation", "problems"} {
		if got, old := text(b, name), "#"+domain.SlugOf(was)+")"; !strings.Contains(text(a, name), old) || strings.Contains(got, old) || !strings.Contains(got, "#"+domain.SlugOf(was+" Now")+")") {
			t.Errorf("%s: the links to the heading: %v", name, regexp.MustCompile(`\]\([^)]*#[^)]*\)`).FindAllString(got, -1))
		}
	}
	if notes := domain.AppNotes(b); len(notes) > 0 {
		t.Errorf("links that lead nowhere: %s", strings.Join(notes, "\n"))
	}
	model.turns = []llm.Message{site(nil)}
	if said := f.ask(t, model, "de novo"); model.pages != pages+2 || !strings.Contains(said, "nothing had to be written") {
		t.Errorf("a page whose links went along counts as changed: %s", said)
	}
}

// A provider that stops answering leaves what was written, and the same call
// goes on from there; a call that ends early is gone on with in the same turn.
func TestWriteSiteGoesOn(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	down := true
	model := &translating{scripted: scripted{turns: []llm.Message{site(nil)}}}
	model.spoil = func(n int, page string) (string, error) {
		if down && n > 9 {
			return "", errors.New("no credit left")
		}
		return page, nil
	}
	said := f.ask(t, model, "um site com a documentação")
	a, err := f.st.App(ctx, f.ws.ID, "guia-do-capivaraflow")
	if err != nil || len(a.Pages) < 5 || len(a.Pages) > 12 || a.Access != domain.AppInternal {
		t.Fatalf("%d pages, %s (%v)", len(a.Pages), a.Access, err)
	}
	if !strings.Contains(said, "The model stopped answering") || !strings.Contains(said, "no credit left") {
		t.Fatalf("what it was told: %s", said)
	}
	last := model.seen[len(model.seen)-1]
	if text := last.Messages[len(last.Messages)-1].Text(); !strings.Contains(text, "of its pages are still to be written") || strings.Contains(text, "leads nowhere") {
		t.Fatalf("the look at the end: %s", text)
	}

	down = false
	model.turns = []llm.Message{site(nil)}
	if said := f.ask(t, model, "continue"); !strings.Contains(said, "The site is whole") {
		t.Fatalf("going on: %s", said)
	}
	a, _ = f.st.App(ctx, f.ws.ID, "guia-do-capivaraflow")
	if notes := domain.AppNotes(a); len(a.Pages) != len(docs.GuidePages())+1 || len(notes) > 0 || model.indexs != 2 {
		t.Fatalf("%d pages, %d indexes; %s", len(a.Pages), model.indexs, strings.Join(notes, "\n"))
	}
	groups := map[string]bool{}
	for _, p := range a.Pages[1:] {
		groups[p.Group] = true
	}
	if len(groups) != len(docs.Guide().Groups) {
		t.Fatalf("groups %v", groups)
	}
}

// An app that is there becomes the site: its own pages go once the new ones
// are ready, and in another language the pages get other addresses.
func TestWriteSiteInAnAppThatIsThere(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	was, err := f.st.SaveApp(ctx, domain.App{WorkspaceID: f.ws.ID, CreatedBy: f.u.ID, Name: "Docs", Access: domain.AppPublic, Pages: []domain.AppPage{
		{Title: "Home", Blocks: []domain.AppBlock{{Type: "text", W: 12, H: 1, Props: map[string]any{"text": "Mine"}}}},
		{Title: "Old", Path: "old", Blocks: []domain.AppBlock{{Type: "text", W: 12, H: 1, Props: map[string]any{"text": "Old"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	model := &translating{scripted: scripted{turns: []llm.Message{turn(call("w", "write_site", map[string]any{"app": "docs", "language": "en"}))}}}
	f.ask(t, model, "put the documentation in the app docs")
	a, _ := f.st.App(ctx, f.ws.ID, was.ID)
	n := len(docs.GuidePages())
	if len(a.Pages) != n+2 || a.Pages[0].AllBlocks()[0].Props["text"] != "Mine" || a.Pages[n+1].Path != "old" || model.pages+model.indexs != 0 {
		t.Fatalf("%d pages, %d requests: in English the guide is copied, beside what was there", len(a.Pages), model.pages+model.indexs)
	}
	if a.Pages[1].Path != docs.GuidePages()[0].Name {
		t.Fatalf("the address of a page in English: /%s", a.Pages[1].Path)
	}

	model.turns = []llm.Message{turn(call("w", "write_site", map[string]any{"app": "docs", "language": "es", "replace": true}))}
	f.ask(t, model, "that app is now the site, in Spanish")
	b, _ := f.st.App(ctx, f.ws.ID, was.ID)
	if len(b.Pages) != n+1 || b.Pages[0].Title != "Homeez" || b.Pages[0].ID != a.Pages[0].ID || b.Theme.Layout != "docs" || b.Icon != "/icon-192.png" || b.Access != domain.AppPublic || b.ID != was.ID {
		t.Fatalf("%d pages, the first %q, layout %q", len(b.Pages), b.Pages[0].Title, b.Theme.Layout)
	}
	if p := b.Pages[1]; p.Path != domain.SlugOf(p.Title) || p.ID != a.Pages[1].ID {
		t.Fatalf("a page in another language: /%s %q", p.Path, p.Title)
	}
	if notes := domain.AppNotes(b); len(notes) > 0 {
		t.Fatalf("notes: %s", strings.Join(notes, "\n"))
	}
}

// Mistakes of the call are said before anything is written.
func TestWriteSiteRefuses(t *testing.T) {
	f := setup(t)
	model := &translating{scripted: scripted{turns: []llm.Message{
		turn(call("a", "write_site", map[string]any{"name": "Docs", "language": "??"})),
		turn(call("b", "write_site", map[string]any{"language": "es"})),
		turn(call("c", "write_site", map[string]any{"language": "es", "app": "nowhere"})),
		turn(call("d", "write_site", map[string]any{"language": "es", "name": "Docs", "project": "Nowhere"})),
	}}}
	said := f.ask(t, model, "site")
	for _, want := range []string{"say which one the site is written in", "say what the site is called", `app \"nowhere\" not found`, `no project \"Nowhere\"`} {
		if !strings.Contains(said, want) {
			t.Errorf("it is not told %s: %s", want, said)
		}
	}
	if apps, _ := f.st.ListApps(context.Background(), f.ws.ID); len(apps) != 0 {
		t.Errorf("%d apps", len(apps))
	}
}
