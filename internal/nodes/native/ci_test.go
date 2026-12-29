package native

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"capivaraflow/internal/infra/resource"
)

// The hint of Build image tells the assistant which kind of file makes a
// definition: the one that has a Dockerfile and a folder.
func TestBuildImageNamesItsKind(t *testing.T) {
	m := regexp.MustCompile(`kind: (\w+)`).FindStringSubmatch(imageBuild().Descriptor().AgentHints)
	if m == nil {
		t.Fatal("no kind in the hint")
	}
	k := resource.KindOf(m[1])
	if k == nil {
		t.Fatalf("there is no kind %q", m[1])
	}
	for _, f := range []string{"dockerfile", "context"} {
		if _, ok := k.Field(f); !ok {
			t.Errorf("a file of kind %s has no %s", m[1], f)
		}
	}
}

func TestArchiveRequest(t *testing.T) {
	for _, c := range []struct{ provider, repo, ref, want, header, value string }{
		{"auto", "https://github.com/ana/shop.git", "abc", "https://api.github.com/repos/ana/shop/tarball/abc", "Authorization", "Bearer tk"},
		{"github", "https://git.corp.example/ana/shop", "main", "https://git.corp.example/api/v3/repos/ana/shop/tarball/main", "Authorization", "Bearer tk"},
		{"auto", "https://gitlab.com/team/sub/site", "v1", "https://gitlab.com/api/v4/projects/team%2Fsub%2Fsite/repository/archive.tar.gz?sha=v1", "PRIVATE-TOKEN", "tk"},
		{"gitea", "https://git.example.com/lia/api.git", "dev", "https://git.example.com/api/v1/repos/lia/api/archive/dev.tar.gz", "Authorization", "token tk"},
	} {
		req, err := archiveRequest(c.provider, c.repo, c.ref, "tk")
		if err != nil || req.URL.String() != c.want || req.Header.Get(c.header) != c.value {
			t.Errorf("%s %s: %v %v %v", c.provider, c.repo, req, err, c.want)
		}
	}
	for _, bad := range [][3]string{{"auto", "git@github.com:ana/shop.git", "main"}, {"auto", "https://git.example.com/a/b", "main"},
		{"github", "https://github.com/shop", "main"}, {"github", "https://github.com/ana/shop", ""}, {"auto", "file:///etc", "x"}} {
		if _, err := archiveRequest(bad[0], bad[1], bad[2], ""); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}

// The folder ends with exactly the archive's files, and nothing in the
// archive writes or points outside it.
func TestUnpackRepo(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	add := func(h tar.Header, body string) {
		h.Size = int64(len(body))
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	add(tar.Header{Name: "shop-abc/", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	add(tar.Header{Name: "shop-abc/Dockerfile", Typeflag: tar.TypeReg, Mode: 0o644}, "FROM alpine")
	add(tar.Header{Name: "shop-abc/bin/run.sh", Typeflag: tar.TypeReg, Mode: 0o755}, "#!/bin/sh")
	add(tar.Header{Name: "shop-abc/../../escape.txt", Typeflag: tar.TypeReg, Mode: 0o644}, "x")
	add(tar.Header{Name: "shop-abc/ok", Typeflag: tar.TypeSymlink, Linkname: "bin/run.sh"}, "")
	add(tar.Header{Name: "shop-abc/out", Typeflag: tar.TypeSymlink, Linkname: "../../secret"}, "")
	add(tar.Header{Name: "shop-abc/abs", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}, "")
	tw.Close()
	gz.Close()

	parent := t.TempDir()
	dir := filepath.Join(parent, "src")
	os.MkdirAll(filepath.Join(dir, "old"), 0o755)
	os.WriteFile(filepath.Join(dir, "old", "stale.txt"), []byte("x"), 0o644)
	if _, _, err := unpackRepo(bytes.NewReader(buf.Bytes()), dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Dockerfile")); string(b) != "FROM alpine" {
		t.Errorf("Dockerfile: %q", b)
	}
	if fi, err := os.Stat(filepath.Join(dir, "bin", "run.sh")); err != nil || fi.Mode()&0o111 == 0 {
		t.Errorf("run.sh: %v %v", fi, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "ok")); err != nil {
		t.Errorf("a link inside the repository was dropped: %v", err)
	}
	for _, gone := range []string{"old", "out", "abs"} {
		if _, err := os.Lstat(filepath.Join(dir, gone)); err == nil {
			t.Errorf("%s is there", gone)
		}
	}
	left, _ := os.ReadDir(parent)
	if len(left) != 1 {
		t.Errorf("something was written outside the folder: %v", left)
	}
	if _, _, err := unpackRepo(bytes.NewReader([]byte("<html>not found</html>")), dir); err == nil {
		t.Error("a page was taken for an archive")
	}
}
