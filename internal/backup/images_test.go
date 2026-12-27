//go:build linux

package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/oci"
)

// madeImages gives a store's images to a backup, as the server does.
type madeImages struct {
	*oci.Store
	names []string
	gone  string // a layer removed since the images were listed
	fail  error
}

func (m madeImages) Made(context.Context) ([]oci.Copy, error) { return m.MadeHere(m.names) }

func (m madeImages) Layer(id string) (oci.Layer, error) {
	if id == m.gone {
		return oci.Layer{}, oci.ErrNotFound
	}
	return m.Store.Layer(id)
}

func (m madeImages) PackLayer(_ context.Context, id string, w io.Writer) error {
	return errors.Join(oci.PackDiff(m.LowersOf([]string{id})[0], w), m.fail)
}

func layerID(what string) string {
	sum := sha256.Sum256([]byte(what))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// makeImage gives a store an image of layers, each a folder with one file.
func makeImage(t *testing.T, s *oci.Store, name, scope string, layers ...string) oci.Image {
	t.Helper()
	var ids []string
	for _, l := range layers {
		dir := filepath.Join(t.TempDir(), "fs")
		write(t, filepath.Join(dir, "app", l), "the file "+l)
		if err := s.AdoptLayer(layerID(l), dir); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, layerID(l))
	}
	img, err := s.Commit(name, scope, oci.ImageConfig{}, ids)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func openImages(t *testing.T, dataDir string) *oci.Store {
	t.Helper()
	s, err := oci.NewStore(filepath.Join(dataDir, "containers", "images"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func imagesManager(t *testing.T, images ImageSource) *Manager {
	data := t.TempDir()
	write(t, filepath.Join(data, "capivaraflow.db"), "db")
	write(t, filepath.Join(data, "userdata", "ws1.db"), "rows")
	return &Manager{DataDir: data, Dir: filepath.Join(data, "backups"), Driver: "sqlite", Version: "test", Images: images,
		Snap: fakeSnap{db: data, ud: filepath.Join(data, "userdata")}, Log: slog.New(slog.DiscardHandler)}
}

func entriesOf(t *testing.T, file string) map[string]int {
	t.Helper()
	out := map[string]int{}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out[h.Name]++
	}
}

// The images made on a server come back on another one, where no registry
// could give them; what they share is stored once.
func TestImagesMadeHereComeBack(t *testing.T) {
	ctx := context.Background()
	from := openImages(t, t.TempDir())
	api := makeImage(t, from, "local/api", "ws1", "base", "api")
	makeImage(t, from, "local/tasks", "ws1", "base", "tasks")
	makeImage(t, from, "local/unused", "ws1", "base", "unused")
	m := imagesManager(t, madeImages{Store: from, names: []string{"local/api:latest", "local/tasks", "nginx:1"}})
	info, err := m.Create(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(info.Manifest.Images, " "); got != "local/api:latest local/tasks:latest" {
		t.Fatalf("images in the manifest: %q", got)
	}
	file := filepath.Join(m.Dir, info.Name)
	base := layersDir + strings.TrimPrefix(layerID("base"), "sha256:") + "/"
	if in := entriesOf(t, file); in[base+layerInfo] != 1 || in[base+"fs/app/base"] != 1 || in[imagesList] != 1 {
		t.Fatalf("entries: %v", in)
	}

	// The other server has an image of the same name, which gives it up.
	data := t.TempDir()
	to := openImages(t, data)
	mine := makeImage(t, to, "local/api", "ws9", "other")
	_, aside, err := Restore(file, data, "", Tools{Images: to})
	if err != nil {
		t.Fatal(err)
	}
	got, err := to.Get("local/api")
	if err != nil || got.ID != api.ID || !to.Allowed("local/api", "ws1") || to.Allowed("local/api", "ws9") {
		t.Fatalf("restored: %+v %v", got, err)
	}
	for i, l := range []string{"api", "base"} {
		if text := read(t, filepath.Join(got.Lowers[i], "app", l)); text != "the file "+l {
			t.Fatalf("%s: %q", l, text)
		}
	}
	if _, err := to.Get("local/tasks"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, filepath.Join(aside, "images", "refs.json")), mine.ID) {
		t.Fatal("the names the images had are not kept aside")
	}
	// Restored again, and with no images wanted, it changes nothing.
	for _, tools := range []Tools{{Images: to}, {}} {
		if _, _, err := Restore(file, data, "", tools); err != nil {
			t.Fatal(err)
		}
	}
	if again, err := to.Get("local/api"); err != nil || again.ID != api.ID {
		t.Fatalf("restored twice: %+v %v", again, err)
	}
}

// An image removed while the backup is made is left out of it; one that
// cannot be read fails the backup, and says which.
func TestImageThatCannotBeCopied(t *testing.T) {
	from := openImages(t, t.TempDir())
	makeImage(t, from, "local/api", "ws1", "base", "api")
	makeImage(t, from, "local/tasks", "ws1", "base", "tasks")
	names := []string{"local/api", "local/tasks"}
	m := imagesManager(t, madeImages{Store: from, names: names, gone: layerID("api")})
	info, err := m.Create(context.Background(), "manual")
	if err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	to := openImages(t, data)
	if _, _, err := Restore(filepath.Join(m.Dir, info.Name), data, "", Tools{Images: to}); err != nil {
		t.Fatal(err)
	}
	if _, err := to.Get("local/tasks"); err != nil {
		t.Errorf("the other image: %v", err)
	}
	if _, err := to.Get("local/api"); !errors.Is(err, oci.ErrNotFound) {
		t.Errorf("the image that was removed: %v", err)
	}

	m = imagesManager(t, madeImages{Store: from, names: names, fail: errors.New("the disk is broken")})
	if _, err := m.Create(context.Background(), "manual"); err == nil || !strings.Contains(err.Error(), "local/api:latest") || !strings.Contains(err.Error(), "the disk is broken") {
		t.Fatalf("a layer that cannot be read: %v", err)
	}
}

// What a backup says of its images is checked: nothing is written outside
// the store, and nothing is taken that is not whole.
func TestRestoreChecksImages(t *testing.T) {
	id := strings.TrimPrefix(layerID("x"), "sha256:")
	described := `{"diffId":"sha256:` + id + `"}`
	outside := t.TempDir()
	for name, c := range map[string]struct {
		entries [][2]string // name, body
		links   map[string]string
		problem string // "" when it is passed over
	}{
		"another layer's description": {entries: [][2]string{{layersDir + id + "/layer.json", `{"diffId":"` + layerID("y") + `"}`}}, problem: "described as another"},
		"a description that is none":  {entries: [][2]string{{layersDir + id + "/layer.json", "x"}}, problem: "of the backup: invalid"},
		"an image without its layer":  {entries: [][2]string{{imagesList, `[{"id":"` + id + `","layers":["` + layerID("x") + `"]}]`}}, problem: "image not found"},
		"a list that is no list":      {entries: [][2]string{{imagesList, `{`}}, problem: "the images of the backup"},
		"files with no description":   {entries: [][2]string{{layersDir + id + "/fs/a", "a"}}},
		"a path that leaves":          {entries: [][2]string{{imagesDir + "../../out", "a"}, {layersDir + "../../out", "a"}}},
		"something of later":          {entries: [][2]string{{imagesDir + "more.json", "{}"}, {layersDir + id + "/more", "a"}}},
		"a link that leads out": {entries: [][2]string{{layersDir + id + "/layer.json", described}, {layersDir + id + "/fs/l", ""}, {layersDir + id + "/fs/l/x", "out"}},
			links: map[string]string{layersDir + id + "/fs/l": outside}},
	} {
		t.Run(name, func(t *testing.T) {
			var entries []tar.Header
			bodies := map[string]string{}
			for _, e := range c.entries {
				h := tar.Header{Name: e[0], Typeflag: tar.TypeReg, Mode: 0o600}
				if to := c.links[e[0]]; to != "" {
					h.Typeflag, h.Linkname = tar.TypeSymlink, to
				}
				entries, bodies[e[0]] = append(entries, h), e[1]
			}
			data := t.TempDir()
			_, _, err := Restore(maliciousBackup(t, entries, bodies), data, "", Tools{Images: openImages(t, data)})
			if c.problem == "" && err != nil || c.problem != "" && (err == nil || !strings.Contains(err.Error(), c.problem)) {
				t.Fatalf("error %v, want %q", err, c.problem)
			}
			for _, p := range []string{filepath.Join(outside, "x"), filepath.Join(data, "out"), filepath.Join(filepath.Dir(data), "out")} {
				if _, err := os.Stat(p); err == nil {
					t.Fatalf("%s was written", p)
				}
			}
		})
	}
}
