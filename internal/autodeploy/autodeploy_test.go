package autodeploy

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"capivaraflow/internal/domain"
)

type call struct{ ws, doc string }

func rig(t *testing.T, fail func(doc string) error) (*Watcher, *[]call) {
	dir := t.TempDir()
	var mu sync.Mutex
	calls := &[]call{}
	w := &Watcher{Dir: dir, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Workspaces: func(context.Context) ([]domain.Workspace, error) {
			return []domain.Workspace{{ID: "w1", Name: "Main"}, {ID: "w2", Name: "Marketing"}}, nil
		},
		Apply: func(_ context.Context, ws domain.Workspace, data []byte) (string, error) {
			mu.Lock()
			*calls = append(*calls, call{ws.ID, strings.TrimSpace(string(data))})
			mu.Unlock()
			if fail != nil {
				if err := fail(string(data)); err != nil {
					return "", err
				}
			}
			return "ok", nil
		}}
	return w, calls
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestScanAppliesChangedFilesInOrder(t *testing.T) {
	w, calls := rig(t, nil)
	ctx := context.Background()
	write(t, w.Dir, "web.yaml", "app: site\nname: Site\n")
	write(t, w.Dir, "data.yaml", "table: quotes\ncolumns: []\n")
	write(t, w.Dir, "marketing/jobs.yml", "kind: job\nname: a\nimage: x\n---\n# nothing\n---\nkind: job\nname: b\nimage: y\n")
	write(t, w.Dir, "notes.txt", "ignored")
	w.Scan(ctx)
	got := *calls
	if len(got) != 4 {
		t.Fatalf("calls %+v", got)
	}
	// The table before the jobs, the jobs before the app; the subfolder's
	// files go to the workspace with that name.
	if !strings.HasPrefix(got[0].doc, "table:") || got[1].ws != "w2" || got[2].ws != "w2" || !strings.HasPrefix(got[3].doc, "app:") || got[3].ws != "w1" {
		t.Fatalf("order %+v", got)
	}
	// Unchanged files are not applied again.
	w.Scan(ctx)
	if len(*calls) != 4 {
		t.Fatalf("applied again: %d", len(*calls))
	}
	write(t, w.Dir, "web.yaml", "app: site\nname: Site 2\n")
	w.Scan(ctx)
	if len(*calls) != 5 {
		t.Fatalf("change not applied: %d", len(*calls))
	}
	files := w.Files()
	if len(files) != 3 || files[0].Status != "applied" {
		t.Fatalf("files %+v", files)
	}
}

func TestScanReportsErrors(t *testing.T) {
	w, _ := rig(t, func(doc string) error {
		if strings.Contains(doc, "bad") {
			return errors.New("image is required")
		}
		return nil
	})
	write(t, w.Dir, "unknown/x.yaml", "job: a\n")
	write(t, w.Dir, "bad.yaml", "job: bad\n")
	w.Scan(context.Background())
	byPath := map[string]File{}
	for _, f := range w.Files() {
		byPath[f.Path] = f
	}
	if f := byPath["unknown/x.yaml"]; f.Status != "error" || !strings.Contains(f.Error, `no workspace named "unknown"`) {
		t.Fatalf("unknown workspace: %+v", f)
	}
	if f := byPath["bad.yaml"]; f.Status != "error" || f.Error != "image is required" {
		t.Fatalf("bad: %+v", f)
	}
}

func TestSplit(t *testing.T) {
	docs := Split([]byte("---\na: 1\n---  \n# only a comment\n---\nb: 2\n"))
	if len(docs) != 2 {
		t.Fatalf("%d docs: %q", len(docs), docs)
	}
}
