package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
	"time"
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
			_, _, err := Restore(p, data, vols)
			if _, serr := os.Stat(filepath.Join(outside, "x")); serr == nil {
				t.Fatalf("the backup wrote outside its folders (restore error: %v)", err)
			}
			if c.write != "" && err == nil {
				t.Fatalf("restoring %s through a link that leaves the folder must fail", c.write)
			}
		})
	}
}
