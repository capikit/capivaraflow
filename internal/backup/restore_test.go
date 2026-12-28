package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/container"
)

// maliciousBackup writes a backup whose entries are listed as given.
func maliciousBackup(t *testing.T, entries []tar.Header, bodies map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	man := `{"format":1,"database":"skipped","volumes":["v"]}`
	all := append([]tar.Header{{Name: "manifest.json", Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(man))}}, entries...)
	bodies["manifest.json"] = man
	for _, h := range all {
		h.ModTime = time.Now()
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len(bodies[h.Name]))
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(bodies[h.Name])); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	gz.Close()
	p := filepath.Join(t.TempDir(), "evil.tar.gz")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// A backup cannot write outside the data directory or its volume through a
// link it made itself: volumes/v/l -> /outside, then volumes/v/l/x.
func TestRestoreDoesNotFollowLinksOut(t *testing.T) {
	outside := t.TempDir()
	for _, c := range []struct {
		name    string
		entries []tar.Header
		write   string
	}{
		{"absolute link in a volume", []tar.Header{
			{Name: "volumes/v/l", Typeflag: tar.TypeSymlink, Linkname: outside},
			{Name: "volumes/v/l/x", Typeflag: tar.TypeReg, Mode: 0o600},
		}, "volumes/v/l/x"},
		{"relative link in a volume", []tar.Header{
			{Name: "volumes/v/l", Typeflag: tar.TypeSymlink, Linkname: "../../../../../../../../../../.." + outside},
			{Name: "volumes/v/l/x", Typeflag: tar.TypeReg, Mode: 0o600},
		}, "volumes/v/l/x"},
		{"link in the data directory", []tar.Header{
			{Name: "userdata/l", Typeflag: tar.TypeSymlink, Linkname: outside},
			{Name: "userdata/l/x", Typeflag: tar.TypeReg, Mode: 0o600},
		}, "userdata/l/x"},
		{"a file over a link", []tar.Header{
			{Name: "userdata/x", Typeflag: tar.TypeSymlink, Linkname: filepath.Join(outside, "x")},
			{Name: "userdata/x", Typeflag: tar.TypeReg, Mode: 0o600},
		}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			data := t.TempDir()
			vols := filepath.Join(data, "containers", "volumes")
			p := maliciousBackup(t, c.entries, map[string]string{c.entries[1].Name: "pwned"})
			_, _, err := Restore(p, data, vols, Tools{})
			if _, serr := os.Stat(filepath.Join(outside, "x")); serr == nil {
				t.Fatalf("the backup wrote outside its folders (restore error: %v)", err)
			}
			if c.write != "" && err == nil {
				t.Fatalf("restoring %s through a link that leaves the folder must fail", c.write)
			}
		})
	}
}

// fakeTools records what a restore hands over for volumes.
type fakeTools struct {
	moved [][2]string
	got   map[string][]string
	fail  error
}

func (f *fakeTools) Move(src, dst string) error {
	f.moved = append(f.moved, [2]string{src, dst})
	return os.Rename(src, dst)
}

func (f *fakeTools) Unpack(dir string, r io.Reader) error {
	if f.fail != nil {
		return f.fail
	}
	for tr := tar.NewReader(r); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		b, _ := io.ReadAll(tr)
		f.got[filepath.Base(dir)] = append(f.got[filepath.Base(dir)], fmt.Sprintf("%s %d %s", h.Name, h.Uid, b))
	}
}

// Volumes go through VolumeTools with their owners; the placeholder older
// backups hold for a volume's folder does not; a failure there is told.
func TestRestoreVolumesThroughTools(t *testing.T) {
	p := maliciousBackup(t, []tar.Header{
		{Name: "volumes/v/", Typeflag: tar.TypeDir, Mode: 0o700},
		{Name: "volumes/v/f", Typeflag: tar.TypeReg, Mode: 0o600, Uid: 70},
		{Name: "volumes/w/f", Typeflag: tar.TypeReg, Mode: 0o600, Uid: 80},
		{Name: "userdata/ws.db", Typeflag: tar.TypeReg, Mode: 0o600},
	}, map[string]string{"volumes/v/f": "one", "volumes/w/f": "two", "userdata/ws.db": "rows"})
	data := t.TempDir()
	vols := filepath.Join(data, "volumes")
	write(t, filepath.Join(vols, "v", "old"), "x")
	f := &fakeTools{got: map[string][]string{}}
	_, aside, err := Restore(p, data, vols, Tools{Volumes: f})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(f.got["v"]) != "[./ 0  f 70 one]" || fmt.Sprint(f.got["w"]) != "[f 80 two]" || read(t, filepath.Join(data, "userdata", "ws.db")) != "rows" {
		t.Errorf("restored %v", f.got)
	}
	if len(f.moved) != 1 || read(t, filepath.Join(aside, "volumes", "v", "old")) != "x" {
		t.Errorf("moved %v", f.moved)
	}
	f.fail = errors.New("no room")
	if _, _, err := Restore(p, data, vols, Tools{Volumes: f}); err == nil || !strings.Contains(err.Error(), "no room") {
		t.Errorf("a failed volume: %v", err)
	}
	f.fail = nil

	// What uses the volumes stops before they move; when it does not, they stay.
	was := len(f.moved)
	busy := errors.New("db did not stop")
	release := func(volumes []string) error {
		if len(f.moved) != was || strings.Join(volumes, " ") != "v" {
			t.Errorf("stopping what uses %v after %d moves", volumes, len(f.moved)-was)
		}
		return busy
	}
	if _, aside, err := Restore(p, data, vols, Tools{Volumes: f, Release: release}); !errors.Is(err, busy) || aside != "" || len(f.moved) != was {
		t.Errorf("a program that goes on: %v, moved to %q", err, aside)
	}
	busy = nil
	if _, _, err := Restore(p, data, vols, Tools{Volumes: f, Release: release}); err != nil || len(f.moved) == was {
		t.Errorf("after they stopped: %v, %d moves", err, len(f.moved)-was)
	}

	s := &volumeStream{}
	if err := s.add(".", &tar.Header{Typeflag: tar.TypeDir}, nil); err != nil {
		t.Errorf("the placeholder is left out: %v", err)
	}
}

// What a program removed while its volume was copied is not there again.
func TestRestoreLeavesOutWhatWasRemoved(t *testing.T) {
	gone := func(name string) tar.Header {
		return tar.Header{Name: name, Typeflag: tar.TypeFifo, PAXRecords: map[string]string{container.PackGone: "1"}}
	}
	p := maliciousBackup(t, []tar.Header{
		{Name: "volumes/v/log/1", Typeflag: tar.TypeReg, Mode: 0o600},
		{Name: "volumes/v/log/2", Typeflag: tar.TypeReg, Mode: 0o600},
		{Name: "volumes/v/tmp/x/y", Typeflag: tar.TypeReg, Mode: 0o600},
		gone("volumes/v/log/1"), gone("volumes/v/tmp"), gone("volumes/v/never"),
		{Name: "volumes/v/tmp", Typeflag: tar.TypeReg, Mode: 0o600}, // a file where the folder was
	}, map[string]string{"volumes/v/log/2": "two", "volumes/v/tmp": "now a file"})
	data := t.TempDir()
	vols := filepath.Join(data, "volumes")
	if _, _, err := Restore(p, data, vols, Tools{}); err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(filepath.Join(vols, "v", "log"))
	if err != nil || len(left) != 1 || read(t, filepath.Join(vols, "v", "log", "2")) != "two" || read(t, filepath.Join(vols, "v", "tmp")) != "now a file" {
		t.Errorf("left: %v %v", left, err)
	}
}

// A volume name in the manifest cannot lead elsewhere.
func TestRestoreRefusesVolumeNames(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	man := `{"format":1,"database":"skipped","volumes":["../../x"]}`
	_ = tw.WriteHeader(&tar.Header{Name: "manifest.json", Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(man))})
	_, _ = tw.Write([]byte(man))
	tw.Close()
	gz.Close()
	p := filepath.Join(t.TempDir(), "b.tar.gz")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Restore(p, t.TempDir(), t.TempDir(), Tools{}); err == nil || !strings.Contains(err.Error(), "unsafe volume name") {
		t.Errorf("got %v", err)
	}
}
