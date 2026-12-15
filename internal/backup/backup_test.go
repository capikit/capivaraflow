package backup

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

// fakeSnap copies files instead of running VACUUM INTO.
type fakeSnap struct{ db, ud string }

func (f fakeSnap) Database(_ context.Context, dst string) error {
	return copyFile(filepath.Join(f.db, "llmflow.db"), dst)
}
func (f fakeSnap) Workspaces() ([]string, error) { return []string{"ws1"}, nil }
func (f fakeSnap) Workspace(_ context.Context, ws, dst string) error {
	return copyFile(filepath.Join(f.ud, ws+".db"), dst)
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o600)
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCreateListRestore(t *testing.T) {
	data := t.TempDir()
	vols := filepath.Join(data, "containers", "volumes")
	write(t, filepath.Join(data, "llmflow.db"), "db-v1")
	write(t, filepath.Join(data, "userdata", "ws1.db"), "rows-v1")
	write(t, filepath.Join(data, "acme", "cert"), "sealed")
	write(t, filepath.Join(vols, "site", "index.html"), "hello")
	if err := os.Symlink("index.html", filepath.Join(vols, "site", "link")); err != nil {
		t.Fatal(err)
	}

	m := &Manager{DataDir: data, Dir: filepath.Join(data, "backups"), Keep: 2, Volumes: true, VolumesDir: vols,
		Driver: "sqlite", Version: "test", Snap: fakeSnap{db: data, ud: filepath.Join(data, "userdata")}, Log: slog.Default()}
	info, err := m.Create(context.Background(), "manual")
	if err != nil {
		t.Fatal(err)
	}
	if info.Manifest.Database != "included" || len(info.Manifest.Volumes) != 1 || info.Manifest.Workspaces[0] != "ws1" {
		t.Fatalf("manifest %+v", info.Manifest)
	}

	// Change everything, then restore.
	write(t, filepath.Join(data, "llmflow.db"), "db-v2")
	write(t, filepath.Join(data, "userdata", "ws1.db"), "rows-v2")
	write(t, filepath.Join(vols, "site", "index.html"), "changed")
	write(t, filepath.Join(vols, "other", "f"), "kept")
	p, err := m.Path(info.Name)
	if err != nil {
		t.Fatal(err)
	}
	_, aside, err := Restore(p, data, vols)
	if err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(data, "llmflow.db")) != "db-v1" || read(t, filepath.Join(data, "userdata", "ws1.db")) != "rows-v1" ||
		read(t, filepath.Join(vols, "site", "index.html")) != "hello" || read(t, filepath.Join(data, "acme", "cert")) != "sealed" {
		t.Fatal("restore did not bring the backup back")
	}
	if l, _ := os.Readlink(filepath.Join(vols, "site", "link")); l != "index.html" {
		t.Fatal("link not restored")
	}
	if read(t, filepath.Join(vols, "other", "f")) != "kept" {
		t.Fatal("a volume the backup does not hold must stay")
	}
	if read(t, filepath.Join(aside, "llmflow.db")) != "db-v2" {
		t.Fatal("the replaced database must be kept aside")
	}

	// Keep: only the newest two remain.
	for range 3 {
		if _, err := m.Create(context.Background(), "schedule"); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := m.List()
	if len(list) != 2 {
		t.Fatalf("kept %d backups, want 2", len(list))
	}
}

func TestNamesAndPaths(t *testing.T) {
	for _, n := range []string{"../x.tar.gz", "llmflow-1.tar.gz", "llmflow-20261214-030000.tar.gz/x"} {
		if ValidName(n) {
			t.Errorf("%q must be refused", n)
		}
	}
	if !ValidName("llmflow-20261214-030000.tar.gz") || !ValidName("llmflow-20261214-030000-2.tar.gz") {
		t.Fatal("valid names refused")
	}
	if _, err := destination("../../etc/passwd", "/d", "/v"); err == nil {
		t.Fatal("escaping path accepted")
	}
	if d, _ := destination("secret.key", "/d", "/v"); d != "" {
		t.Fatal("unknown top-level entries are skipped")
	}
	if d, _ := destination("volumes/site/a", "/d", "/v"); d != "/v/site/a" {
		t.Fatal(d)
	}
}
