package domain

import "testing"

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
	bs := a.Pages[0].Blocks
	if bs[0].ID == "" || bs[0].X != 6 || bs[0].H != 2 || bs[0].Props == nil {
		t.Fatalf("block 0 not fixed: %+v", bs[0])
	}
	if bs[1].W != 12 || bs[2].ID == "b" || bs[2].Y != 0 {
		t.Fatalf("blocks not fixed: %+v %+v", bs[1], bs[2])
	}
}

func TestAppNormalizeRejects(t *testing.T) {
	for name, a := range map[string]App{
		"no name":      {},
		"bad slug":     {Name: "x", Slug: "Not OK"},
		"bad access":   {Name: "x", Access: "world"},
		"bad block":    {Name: "x", Pages: []AppPage{{Blocks: []AppBlock{{Type: "html"}}}}},
		"same path":    {Name: "x", Pages: []AppPage{{Title: "a"}, {Title: "b"}}},
		"invalid path": {Name: "x", Pages: []AppPage{{Path: "a b"}}},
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
	for _, b := range a.Pages[0].Blocks {
		if seen[b.ID] {
			t.Fatalf("duplicate block id %q", b.ID)
		}
		seen[b.ID] = true
	}
}
