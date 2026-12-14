package oci

import (
	"archive/tar"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParseReference(t *testing.T) {
	for in, want := range map[string]string{
		"python:3.13-alpine":            "registry-1.docker.io/library/python:3.13-alpine",
		"alpine":                        "registry-1.docker.io/library/alpine:latest",
		"grafana/grafana":               "registry-1.docker.io/grafana/grafana:latest",
		"docker.io/library/nginx:1.27":  "registry-1.docker.io/library/nginx:1.27",
		"ghcr.io/org/app:v1":            "ghcr.io/org/app:v1",
		"localhost:5000/team/app":       "localhost:5000/team/app:latest",
		"quay.io/a/b@sha256:" + hex64(): "quay.io/a/b@sha256:" + hex64(),
	} {
		r, err := ParseReference(in)
		if err != nil || r.String() != want {
			t.Errorf("%s -> %q, %v; want %q", in, r.String(), err, want)
		}
	}
	if r, _ := ParseReference("python:3.13"); r.Short() != "python:3.13" {
		t.Errorf("short = %s", r.Short())
	}
	for _, bad := range []string{"", "UPPER/case", "x@md5:abc"} {
		if _, err := ParseReference(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
}

func hex64() string { return "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" }

type entry struct {
	name, body, link string
	typ              byte
}

func layer(t *testing.T, es ...entry) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, e := range es {
		h := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: 0o644, Linkname: e.link, Size: int64(len(e.body))}
		if e.typ == 0 {
			h.Typeflag = tar.TypeReg
		}
		if h.Typeflag == tar.TypeDir {
			h.Mode, h.Size = 0o755, 0
		}
		if h.Typeflag != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	return &b
}

func TestApplyLayersWhiteoutsAndLinks(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(applyLayer(root, layer(t,
		entry{name: "usr/", typ: tar.TypeDir},
		entry{name: "usr/lib/", typ: tar.TypeDir},
		entry{name: "lib", typ: tar.TypeSymlink, link: "usr/lib"},
		entry{name: "etc/", typ: tar.TypeDir},
		entry{name: "etc/a", body: "a"},
		entry{name: "etc/b", body: "b"},
		entry{name: "data/", typ: tar.TypeDir},
		entry{name: "data/old", body: "old"},
	), "", false))
	// A later layer writes through the /lib symlink, deletes a file and
	// makes /data opaque (with its new entry listed before the marker).
	must(applyLayer(root, layer(t,
		entry{name: "lib/libx.so", body: "x"},
		entry{name: "etc/.wh.a"},
		entry{name: "data/new", body: "new"},
		entry{name: "data/.wh..wh..opq"},
		entry{name: "etc/hard", typ: tar.TypeLink, link: "etc/b"},
	), "", false))
	if b, _ := os.ReadFile(filepath.Join(root, "usr/lib/libx.so")); string(b) != "x" {
		t.Fatal("write through symlink failed")
	}
	if _, err := os.Stat(filepath.Join(root, "etc/a")); !os.IsNotExist(err) {
		t.Fatal("whiteout ignored")
	}
	if _, err := os.Stat(filepath.Join(root, "data/old")); !os.IsNotExist(err) {
		t.Fatal("opaque dir kept lower content")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "data/new")); string(b) != "new" {
		t.Fatal("opaque dir lost this layer's content")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "etc/hard")); string(b) != "b" {
		t.Fatal("hard link")
	}
}

func TestLayersCannotEscapeRoot(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	os.Mkdir(root, 0o755)
	err := applyLayer(root, layer(t,
		entry{name: "../../outside", body: "x"},
		entry{name: "esc", typ: tar.TypeSymlink, link: "/../../.."},
		entry{name: "esc/pwned", body: "x"},
		entry{name: "rel", typ: tar.TypeSymlink, link: "../../.."},
		entry{name: "rel/pwned2", body: "x"},
	), "", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(parent, "outside"), filepath.Join(parent, "pwned"), filepath.Join(parent, "pwned2"), "/pwned"} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("%s was written outside the root", p)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "outside")); err != nil {
		t.Fatal("cleaned path should land inside the root")
	}
	if _, err := os.Stat(filepath.Join(root, "pwned")); err != nil {
		t.Fatal("symlink escape should resolve to the root")
	}
}

// TestImportDockerSave imports a local Docker image when one is named; it
// never downloads anything.
func TestImportDockerSave(t *testing.T) {
	image := os.Getenv("LLMFLOW_TEST_DOCKER_IMAGE")
	if image == "" {
		t.Skip("set LLMFLOW_TEST_DOCKER_IMAGE to a local image")
	}
	tarPath := filepath.Join(t.TempDir(), "img.tar")
	if out, err := exec.Command("docker", "save", "-o", tarPath, image).CombinedOutput(); err != nil {
		t.Skipf("docker save: %v %s", err, out)
	}
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	img, err := s.Import(tarPath, "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range img.Lowers {
		if _, err := os.Lstat(filepath.Join(d, "bin/sh")); err == nil {
			found = true
		}
	}
	if !found {
		t.Fatalf("no /bin/sh in %v", img.Lowers)
	}
	got, err := s.Get(image)
	if err != nil || got.ID != img.ID {
		t.Fatalf("get by name: %v", err)
	}
	if list, _ := s.List(); len(list) != 1 {
		t.Fatalf("list = %d", len(list))
	}
	if gone, err := s.Remove(image, nil); err != nil || !gone {
		t.Fatalf("remove: %v %v", gone, err)
	}
}
