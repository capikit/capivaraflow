package domain

import (
	"regexp"
	"strings"
	"testing"
)

func TestAppNormalize(t *testing.T) {
	a := App{Name: "Painel de Cotações", Pages: []AppPage{{Title: "Home", Blocks: []AppBlock{
		{Type: "stat", X: 10, W: 6},
		{ID: "b", Type: "text", W: 20},
		{ID: "b", Type: "heading", Y: -3},
	}}}}
	if err := a.Normalize(); err != nil {
		t.Fatal(err)
	}
	if a.Slug != "painel-de-cotacoes" || a.Access != AppInternal {
		t.Fatalf("slug/access = %q/%q", a.Slug, a.Access)
	}
	bs := a.Pages[0].AllBlocks()
	if len(a.Pages[0].Sections) != 1 || a.Pages[0].Blocks != nil {
		t.Fatalf("blocks were not moved into one section: %+v", a.Pages[0])
	}
	if bs[0].ID == "" || bs[0].X != 6 || bs[0].H != 2 || bs[0].Props == nil {
		t.Fatalf("block 0 not fixed: %+v", bs[0])
	}
	if bs[1].W != 12 || bs[2].ID == "b" || bs[2].Y != 0 {
		t.Fatalf("blocks not fixed: %+v %+v", bs[1], bs[2])
	}
}

func TestAppNormalizeRejects(t *testing.T) {
	for name, a := range map[string]App{
		"no name":                    {},
		"bad slug":                   {Name: "x", Slug: "Not OK"},
		"bad access":                 {Name: "x", Access: "world"},
		"bad block":                  {Name: "x", Pages: []AppPage{{Blocks: []AppBlock{{Type: "html"}}}}},
		"same path":                  {Name: "x", Pages: []AppPage{{Title: "a"}, {Title: "b"}}},
		"invalid path":               {Name: "x", Pages: []AppPage{{Path: "a b"}}},
		"css in a colour":            {Name: "x", Theme: AppTheme{Accent: "red; background: url(x)"}},
		"script in a picture":        {Name: "x", Pages: []AppPage{{Sections: []AppSection{{Style: AppStyle{Image: `https://x/a.png");}body{display:none`}}}}}},
		"unknown vertical alignment": {Name: "x", Pages: []AppPage{{Blocks: []AppBlock{{Type: "text", Style: AppStyle{VAlign: "center"}}}}}},
		"script link":                {Name: "x", Pages: []AppPage{{Blocks: []AppBlock{{Type: "button", Props: map[string]any{"link": "javascript:alert(1)"}}}}}},
		"data picture":               {Name: "x", Pages: []AppPage{{Blocks: []AppBlock{{Type: "image", Props: map[string]any{"url": "data:text/html,x"}}}}}},
		"unknown shadow":             {Name: "x", Pages: []AppPage{{Blocks: []AppBlock{{Type: "text", Style: AppStyle{Shadow: "huge"}}}}}},
		"filter without column":      {Name: "x", Pages: []AppPage{{Filters: []AppFilter{{Kind: "select"}}}}},
		"odd refresh":                {Name: "x", Pages: []AppPage{{Refresh: 7}}},
	} {
		if err := a.Normalize(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestSlugOf(t *testing.T) {
	for in, want := range map[string]string{"Fábrica de Vídeos!": "fabrica-de-videos", "  ": "app", "A--B": "a-b"} {
		if got := SlugOf(in); got != want {
			t.Errorf("SlugOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAppBlockIDsAreUnique(t *testing.T) {
	a := App{Name: "x", Pages: []AppPage{{Title: "p"}}}
	for range 50 {
		a.Pages[0].Blocks = append(a.Pages[0].Blocks, AppBlock{Type: "text"})
	}
	a.Pages[0].Blocks = append(a.Pages[0].Blocks, AppBlock{ID: "same", Type: "text"}, AppBlock{ID: "same", Type: "text"})
	if err := a.Normalize(); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, b := range a.Pages[0].AllBlocks() {
		if seen[b.ID] {
			t.Fatalf("duplicate block id %q", b.ID)
		}
		seen[b.ID] = true
	}
}

// Sections keep their blocks apart, a block is found with its page (whose
// filters apply to it).
func TestAppSectionsAndFilters(t *testing.T) {
	pad := 24
	a := App{Name: "Shop", Theme: AppTheme{Accent: "#0a84c6", Mode: "dark", Font: "serif"}, Pages: []AppPage{{Title: "Home",
		Filters: []AppFilter{{Label: "When", Kind: "period"}, {Label: "City", Kind: "select", Column: "city", Options: []string{"A", "B"}}},
		Sections: []AppSection{
			{Name: "Hero", Style: AppStyle{Background: "#111827", Color: "#fff", Padding: &pad, Width: "full", Hide: []string{"phone"}},
				Blocks: []AppBlock{{Type: "heading"}}},
			{Blocks: []AppBlock{{Type: "gauge"}, {Type: "card", Style: AppStyle{Frame: "plain", Align: "center"}}}},
		}}}}
	if err := a.Normalize(); err != nil {
		t.Fatal(err)
	}
	p := a.Pages[0]
	if p.Filters[0].Column != "created_at" || p.Filters[0].Default != "30d" || p.Filters[0].ID == "" || p.Filters[0].ID == p.Filters[1].ID {
		t.Fatalf("filters: %+v", p.Filters)
	}
	if p.Sections[0].ID == "" || p.Sections[0].ID == p.Sections[1].ID || len(p.AllBlocks()) != 3 {
		t.Fatalf("sections: %+v", p.Sections)
	}
	b, page, ok := a.Block(p.Sections[1].Blocks[1].ID)
	if !ok || b.Type != "card" || len(page.Filters) != 2 {
		t.Fatalf("block lookup: %+v %v", b, ok)
	}
}

// The guide explains every setting a block reads: a model writes what it says.
func TestAppGuideNamesWhatBlocksRead(t *testing.T) {
	if len(AppBlockProps) != len(AppBlockTypes) {
		t.Errorf("%d blocks with settings, %d blocks", len(AppBlockProps), len(AppBlockTypes))
	}
	for _, kind := range AppBlockTypes {
		reads, ok := AppBlockProps[kind]
		if !ok {
			t.Errorf("%s: its settings are not listed", kind)
		}
		_, line, ok := strings.Cut(AppGuide, "\n- "+kind+" {")
		if !ok {
			t.Errorf("%s: not in the guide", kind)
			continue
		}
		line, _, _ = strings.Cut(line, "\n- ")
		for _, name := range reads {
			if !regexp.MustCompile(`\b` + name + `\b`).MatchString(line) {
				t.Errorf("%s: the guide does not say %q", kind, name)
			}
		}
	}
}
