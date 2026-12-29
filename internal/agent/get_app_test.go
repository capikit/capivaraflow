package agent_test

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
)

// An app too large to be read at once comes as the list of its pages, and each
// is read by its path or its title: cut in the middle, a model would save it
// again without the rest.
func TestGetAppByPage(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	text := func(s string) []domain.AppBlock {
		return []domain.AppBlock{{Type: "text", W: 12, H: 1, Props: map[string]any{"text": s}}}
	}
	was, err := f.st.SaveApp(ctx, domain.App{WorkspaceID: f.ws.ID, CreatedBy: f.u.ID, Name: "Handbook", Slug: "handbook", Access: domain.AppInternal, Pages: []domain.AppPage{
		{Title: "Start", Blocks: text("At the door")},
		{Title: "Opening", Path: "opening", Group: "Every day", Summary: "The first coffee.", Source: "guide/opening", Blocks: text("Turn the lights on")},
		{Title: "History", Path: "history", Blocks: text(strings.Repeat("Long words. ", 2400))}}})
	if err != nil {
		t.Fatal(err)
	}
	do := func(tool string, args map[string]any) string {
		t.Helper()
		args["app"] = "handbook"
		return f.ask(t, &scripted{turns: []llm.Message{turn(call("c", tool, args))}}, "the handbook")
	}
	for name, c := range map[string]struct {
		page      string
		want, not []string
	}{
		"the list":       {"", []string{"its pages come only by name", "/opening Opening", "/history History"}, []string{"At the door", "Long words"}},
		"by its path":    {"/opening", []string{"Turn the lights on", "Every day", "The first coffee."}, []string{"At the door"}},
		"by its title":   {"Opening", []string{"Turn the lights on"}, []string{"At the door"}},
		"a long one":     {"history", []string{"Long words"}, []string{"cut here"}},
		"the first one":  {"home", []string{"At the door"}, []string{"Turn the lights on"}},
		"one not in it":  {"closing", []string{`has no page \"closing\"`, "/opening Opening"}, []string{"At the door"}},
		"the whole path": {"/", []string{"At the door"}, []string{"Turn the lights on"}},
	} {
		got := do("get_app", map[string]any{"page": c.page})
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: no %q in %.900s", name, w, got)
			}
		}
		for _, w := range c.not {
			if strings.Contains(got, w) {
				t.Errorf("%s: %q is not what was asked for", name, w)
			}
		}
	}

	// A page written again keeps what it is about when the model leaves it out.
	do("save_app_page", map[string]any{"page": map[string]any{"title": "Opening", "path": "opening",
		"blocks": []any{map[string]any{"type": "text", "w": 12, "h": 1, "props": map[string]any{"text": "Open the door"}}}}})
	a, err := f.st.App(ctx, f.ws.ID, was.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p := a.Pages[1]; p.AllBlocks()[0].Props["text"] != "Open the door" || p.Group != "Every day" || p.Summary != "The first coffee." || p.Source != "guide/opening" {
		t.Errorf("the page saved: %+v", p)
	}
}
