//go:build linux

package oci

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// treeOf describes every entry under dir: what it is, its mode, time and
// attributes, what is in it, and which other name is the same file.
func treeOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	out, first := map[string]string{}, map[fileID]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if rel == "." {
			out[rel] = fmt.Sprintf("opaque=%v", IsOpaque(p))
			return nil
		}
		if IsWhiteout(p, fi) {
			out[rel] = "gone"
			return nil
		}
		text := fmt.Sprintf("%v %s", fi.Mode(), fi.ModTime().UTC().Format(time.RFC3339Nano))
		switch {
		case fi.IsDir():
			text += fmt.Sprintf(" opaque=%v", IsOpaque(p))
		case fi.Mode().IsRegular():
			body, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			text += " " + string(body)
			if id, several := fileIDOf(fi); several {
				if first[id] == "" {
					first[id] = rel
				}
				text += " =" + first[id]
			}
		case fi.Mode()&fs.ModeSymlink != 0:
			to, _ := os.Readlink(p)
			text += " -> " + to
		}
		if v := xattrs(p)["user.note"]; v != "" {
			text += " note=" + v
		}
		out[rel] = text
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A layer packed and unpacked again is the same layer: what it deletes and
// hides, links, modes, times and attributes included.
func TestPackDiff(t *testing.T) {
	when := time.Date(2026, 12, 1, 10, 30, 15, 123456789, time.UTC)
	long := strings.Repeat("deep-folder/", 20) + "file"
	note := reg("etc/note", "read me", 0o640)
	note.h.PAXRecords = map[string]string{paxXattr + "user.note": "kept"}
	entries := []hent{
		dirE("etc/", 0o750), reg("etc/a", "one file", 0o644), linkE("etc/b", "etc/a", tar.TypeLink), note, wh("etc/.wh.old"),
		dirE("var/", 0o1777), wh("var/.wh..wh..opq"), reg("var/x", "", 0o600),
		linkE("bin", "usr/bin", tar.TypeSymlink), {h: tar.Header{Name: "pipe", Typeflag: tar.TypeFifo, Mode: 0o600}},
		reg(long, "far down", 0o644),
	}
	for i := range entries {
		entries[i].h.ModTime, entries[i].h.Format = when, tar.FormatPAX
	}
	for _, attributes := range []bool{false, true} {
		t.Run(fmt.Sprintf("deletions as attributes %v", attributes), func(t *testing.T) {
			forceXWhiteout = attributes
			defer func() { forceXWhiteout = false }()
			dir := unpackStack(t, false, tarH(t, entries...))[0]
			want := treeOf(t, dir)
			if want["etc/old"] != "gone" || !strings.HasSuffix(want["etc/b"], "=etc/a") || !strings.Contains(want["var"], "opaque=true") || !strings.Contains(want["etc/note"], "note=kept") {
				t.Fatalf("the layer to pack is not what it should be: %v", want)
			}
			var packed bytes.Buffer
			if err := PackDiff(dir, &packed); err != nil {
				t.Fatal(err)
			}
			got := treeOf(t, unpackStack(t, false, &packed)[0])
			// Folders nobody listed get their times from when they were made.
			for name := range want {
				if strings.HasPrefix(name, "deep-folder") && !strings.HasSuffix(name, "file") {
					delete(want, name)
					delete(got, name)
				}
			}
			if !reflect.DeepEqual(got, want) {
				for name, text := range want {
					if got[name] != text {
						t.Errorf("%s: %q, want %q", name, got[name], text)
					}
				}
				t.Fatalf("%d entries, want %d", len(got), len(want))
			}
		})
	}
	if err := PackDiff(filepath.Join(t.TempDir(), "none"), &bytes.Buffer{}); err == nil {
		t.Fatal("a layer that is not there was packed")
	}
}

// move takes c and its layers from one store to another.
func move(t *testing.T, from, to *Store, c Copy) {
	t.Helper()
	for _, id := range c.Layers {
		l, err := from.Layer(id)
		if err != nil {
			t.Fatal(err)
		}
		var archive bytes.Buffer
		if err := PackDiff(from.LowersOf([]string{id})[0], &archive); err != nil {
			t.Fatal(err)
		}
		if err := to.PutLayer(l, &archive); err != nil {
			t.Fatal(err)
		}
	}
	if err := to.Receive(c); err != nil {
		t.Fatal(err)
	}
}

// Only what was made here is taken along, with who may use it: a registry
// has the rest.
func TestImagesOfThisServerMove(t *testing.T) {
	from, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	to, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base, err := from.Import(saveArchive(t, "registry.example.com/base:1", tarOf(lentry{name: "bin", body: "tool"})), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := from.pulled("registry.example.com/base:1", Auth{}, "", base.ID); err != nil {
		t.Fatal(err)
	}
	build := func(name, scope, body string) Image {
		dir := t.TempDir()
		fsDir := filepath.Join(dir, "fs")
		if err := ApplyDiff(mkdir(t, fsDir), bytes.NewReader(tarOf(lentry{name: "app", body: body})), "", false, nil); err != nil {
			t.Fatal(err)
		}
		id := digest([]byte("step " + body))
		if err := from.AdoptLayer(id, fsDir); err != nil {
			t.Fatal(err)
		}
		img, err := from.Commit(name, scope, base.Config, append(append([]string{}, base.Layers...), id))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	app, older := build("local/app", "ws-a", "v1"), build("local/older", "", "v0")
	if err := from.Tag("local/app", "local/app:stable", "ws-a"); err != nil {
		t.Fatal(err)
	}

	list, err := from.MadeHere([]string{"local/app", "local/app:stable", "registry.example.com/base:1", "local/older", "local/none", "Not A Name"})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != app.ID || list[1].ID != older.ID || len(list[0].Names) != 2 {
		t.Fatalf("taken along: %+v", list)
	}
	for _, c := range list {
		if err := to.Receive(c); !errors.Is(err, ErrNotFound) {
			t.Fatalf("an image without its layers was taken: %v", err)
		}
		move(t, from, to, c)
	}
	got, err := to.Get("local/app:stable")
	if err != nil || got.ID != app.ID || !reflect.DeepEqual(got.Layers, app.Layers) || got.Size != app.Size {
		t.Fatalf("on the other server: %+v %v", got, err)
	}
	if b, err := os.ReadFile(filepath.Join(got.Lowers[0], "app")); err != nil || string(b) != "v1" {
		t.Fatalf("app = %q %v", b, err)
	}
	if !to.Allowed("local/app", "ws-a") || to.Allowed("local/app", "ws-b") || !to.Allowed("local/older", "ws-b") {
		t.Fatal("who may use an image is not what it was")
	}
	if l, err := to.Layer(app.Layers[1]); err != nil || !l.Built {
		t.Fatalf("layer: %+v %v", l, err)
	}

	for name, c := range map[string]Copy{
		"image id": {Image: Image{ID: "../../x"}},
		"layer id": {Image: Image{ID: app.ID, Layers: []string{"sha256:../../../../../../../../../../../../../../../../../../../../../../"}}},
		"name":     {Image: Image{ID: app.ID, Layers: app.Layers}, Names: map[string][]string{"UPPER": nil}},
	} {
		if err := to.Receive(c); err == nil {
			t.Errorf("a bad %s was taken", name)
		}
	}
	if err := to.PutLayer(Layer{ID: "sha256:../x"}, &bytes.Buffer{}); err == nil {
		t.Error("a bad layer id was taken")
	}
	if err := to.PutLayer(Layer{ID: digest([]byte("x"))}, strings.NewReader("not an archive")); err == nil {
		t.Error("a layer that is no archive was taken")
	}
	if _, err := to.Layer(digest([]byte("x"))); !errors.Is(err, ErrNotFound) {
		t.Errorf("a layer that is not here: %v", err)
	}
}

func mkdir(t *testing.T, dir string) string {
	t.Helper()
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// An image that is only ever built here is not asked of a public registry,
// where somebody else could have its name.
func TestMissingBuiltImageIsNotPulled(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // a request would fail with this
	for _, name := range []string{"local/app:latest", "docker.io/local/app"} {
		if _, err := s.Ensure(ctx, name, Auth{Scope: "ws"}, false, nil); !errors.Is(err, ErrNotBuilt) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.Ensure(ctx, "registry.example.com/local/app:1", Auth{}, false, nil); err == nil || errors.Is(err, ErrNotBuilt) {
		t.Errorf("another registry's image: %v", err)
	}
}
