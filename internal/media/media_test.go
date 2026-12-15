package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

type fakeRecords struct{ items map[string]Item }

func (f *fakeRecords) MediaItems(_ context.Context, ws string) ([]Item, error) {
	var out []Item
	for _, it := range f.items {
		if it.WorkspaceID == ws {
			out = append(out, it)
		}
	}
	return out, nil
}
func (f *fakeRecords) MediaItem(_ context.Context, id string) (Item, error) {
	it, ok := f.items[id]
	if !ok {
		return Item{}, domain.ErrNotFound
	}
	return it, nil
}
func (f *fakeRecords) MediaSize(_ context.Context, ws string) (int64, error) {
	var n int64
	for _, it := range f.items {
		if it.WorkspaceID == ws {
			n += it.Size
		}
	}
	return n, nil
}
func (f *fakeRecords) AddMedia(_ context.Context, it Item) error { f.items[it.ID] = it; return nil }
func (f *fakeRecords) DeleteMedia(_ context.Context, _, id string) error {
	delete(f.items, id)
	return nil
}

var png = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)

// Only pictures get in, told by their bytes; a picture belongs to its
// workspace; and no name or id leads out of the library's folder.
func TestLibrary(t *testing.T) {
	ctx := context.Background()
	l := &Library{Dir: t.TempDir(), Records: &fakeRecords{items: map[string]Item{}}}
	it, err := l.Add(ctx, "w1", "u1", "../../etc/lo go.png", bytes.NewReader(png))
	if err != nil || it.Type != "image/png" || it.Size != int64(len(png)) || it.Name != "lo go.png" || it.URL != Path(it.ID) || !ValidID(it.ID) {
		t.Fatalf("add: %+v %v", it, err)
	}
	if _, err := os.Stat(filepath.Join(l.Dir, "w1", it.ID)); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"page.png":   "<html><script>alert(1)</script></html>",
		"draw.svg":   `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"empty.png":  "",
		"script.gif": "#!/bin/sh\necho hi",
	} {
		if _, err := l.Add(ctx, "w1", "u1", name, strings.NewReader(body)); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s was accepted: %v", name, err)
		}
	}
	big := io.MultiReader(bytes.NewReader(png), io.LimitReader(zeros{}, MaxFileBytes))
	if _, err := l.Add(ctx, "w1", "u1", "big.png", big); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("a picture over the limit was accepted: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(l.Dir, "w1")); len(left) != 1 {
		t.Errorf("refused uploads left files behind: %v", left)
	}
	if _, err := l.Add(ctx, "../w2", "u1", "a.png", bytes.NewReader(png)); err == nil {
		t.Error("a workspace id with a path was accepted")
	}
	got, f, err := l.Open(ctx, it.ID)
	if err != nil || got.ID != it.ID {
		t.Fatalf("open: %v", err)
	}
	f.Close()
	for _, id := range []string{"../w1/" + it.ID, "nope", strings.Repeat("a", 32)} {
		if _, _, err := l.Open(ctx, id); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("open %q: %v", id, err)
		}
	}
	if _, err := l.Remove(ctx, "w2", it.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("another workspace deleted the picture: %v", err)
	}
	if _, err := l.Remove(ctx, "w1", it.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := l.Open(ctx, it.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Error("a deleted picture still opens")
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}
