package backup

import (
	"archive/tar"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeSnap copies files instead of running VACUUM INTO.
type fakeSnap struct{ db, ud string }

func (f fakeSnap) Database(_ context.Context, dst string) error {
	return copyFile(filepath.Join(f.db, "capivaraflow.db"), dst)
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
	write(t, filepath.Join(data, "capivaraflow.db"), "db-v1")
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
	write(t, filepath.Join(data, "capivaraflow.db"), "db-v2")
	write(t, filepath.Join(data, "userdata", "ws1.db"), "rows-v2")
	write(t, filepath.Join(vols, "site", "index.html"), "changed")
	write(t, filepath.Join(vols, "other", "f"), "kept")
	p, err := m.Path(info.Name)
	if err != nil {
		t.Fatal(err)
	}
	_, aside, err := Restore(p, data, vols, Tools{})
	if err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(data, "capivaraflow.db")) != "db-v1" || read(t, filepath.Join(data, "userdata", "ws1.db")) != "rows-v1" ||
		read(t, filepath.Join(vols, "site", "index.html")) != "hello" || read(t, filepath.Join(data, "acme", "cert")) != "sealed" {
		t.Fatal("restore did not bring the backup back")
	}
	if l, _ := os.Readlink(filepath.Join(vols, "site", "link")); l != "index.html" {
		t.Fatal("link not restored")
	}
	if read(t, filepath.Join(vols, "other", "f")) != "kept" {
		t.Fatal("a volume the backup does not hold must stay")
	}
	if read(t, filepath.Join(aside, "capivaraflow.db")) != "db-v2" {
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
	for _, n := range []string{"../x.tar.gz", "capivaraflow-1.tar.gz", "capivaraflow-20261214-030000.tar.gz/x"} {
		if ValidName(n) {
			t.Errorf("%q must be refused", n)
		}
	}
	if !ValidName("capivaraflow-20261214-030000.tar.gz") || !ValidName("capivaraflow-20261214-030000-2.tar.gz") {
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

// Settings changed while running take effect at once and are remembered;
// retention by age never deletes the newest backup.
func TestConfigureAndRetentionByAge(t *testing.T) {
	dir := t.TempDir()
	var saved Settings
	m := &Manager{Dir: dir, Keep: 7, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Persist: func(_ context.Context, s Settings) error { saved = s; return nil }}
	defer m.Stop()
	for _, line := range []string{"every day", "TZ=UTC"} {
		if err := m.Configure(context.Background(), Settings{Schedule: line, Keep: 3}); err == nil {
			t.Fatalf("%q, which is not cron, was accepted", line)
		}
		if err := m.Start(line); err == nil {
			t.Fatalf("a server started with the schedule %q", line)
		}
	}
	if err := m.Configure(context.Background(), Settings{Schedule: " 30 2 * * 0 ", Keep: 0, KeepDays: 10}); err != nil {
		t.Fatal(err)
	}
	if next := m.Next(); saved.Schedule != "30 2 * * 0" || saved.KeepDays != 10 || !next.After(time.Now()) || next.Weekday() != time.Sunday || next.Format("15:04") != "02:30" {
		t.Fatalf("saved %+v, next %v", saved, next)
	}
	// A paused server keeps the settings and makes none by itself.
	m.Paused = true
	if err := m.Configure(context.Background(), saved); err != nil || !m.Next().IsZero() || m.Settings().Schedule != "30 2 * * 0" {
		t.Fatalf("paused: %v, next %v, %+v", err, m.Next(), m.Settings())
	}
	m.Paused = false
	if err := m.Configure(context.Background(), Settings{KeepDays: 10}); err != nil || !m.Next().IsZero() {
		t.Fatalf("turning the schedule off: %v, next %v", err, m.Next())
	}
	now := time.Now()
	for _, days := range []int{40, 20, 15, 3} {
		at := now.AddDate(0, 0, -days)
		name := filepath.Join(dir, "capivaraflow-"+at.Format("20060102-150405")+".tar.gz")
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(name, at, at)
	}
	m.prune()
	list, _ := m.List()
	if len(list) != 1 {
		t.Fatalf("after pruning by age: %d backups, want the 3-day-old one", len(list))
	}
	os.Chtimes(filepath.Join(dir, list[0].Name), now.AddDate(0, 0, -90), now.AddDate(0, 0, -90))
	m.prune()
	if list, _ = m.List(); len(list) != 1 {
		t.Fatal("the only backup was deleted for being old")
	}
}

// With an engine that archives volumes itself, the backup takes its archive
// and stores it under volumes/NAME.
func TestVolumesPackedByTheEngine(t *testing.T) {
	data := t.TempDir()
	vols := filepath.Join(data, "containers", "volumes")
	write(t, filepath.Join(data, "capivaraflow.db"), "db")
	write(t, filepath.Join(vols, "pg", "unreadable"), "x")
	write(t, filepath.Join(data, "userdata", "ws1.db"), "rows")
	m := &Manager{DataDir: data, Dir: filepath.Join(data, "backups"), Volumes: true, VolumesDir: vols,
		Driver: "sqlite", Version: "test", Snap: fakeSnap{db: data, ud: filepath.Join(data, "userdata")}, Log: slog.Default()}
	m.PackVolume = func(_ context.Context, name string, w io.Writer) error {
		tw := tar.NewWriter(w)
		_ = tw.WriteHeader(&tar.Header{Name: "base/", Typeflag: tar.TypeDir, Mode: 0o700, Uid: 70})
		_ = tw.WriteHeader(&tar.Header{Name: "base/PG_VERSION", Mode: 0o600, Size: 3, Uid: 70})
		_, _ = tw.Write([]byte("17\n"))
		return tw.Close()
	}
	info, err := m.Create(context.Background(), "manual")
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(vols, "pg", "unreadable"), "changed")
	if _, _, err := Restore(filepath.Join(m.Dir, info.Name), data, vols, Tools{}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(vols, "pg", "base", "PG_VERSION")); err != nil || string(b) != "17\n" {
		t.Fatalf("restored: %q %v", b, err)
	}
	m.PackVolume = func(context.Context, string, io.Writer) error { return os.ErrPermission }
	if _, err := m.Create(context.Background(), "manual"); err == nil {
		t.Fatal("a volume that cannot be read must fail the backup")
	}
}
