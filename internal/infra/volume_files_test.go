package infra

import (
	"capivaraflow/internal/infra/supply"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

// volumeEngine keeps volumes as folders under dir, like the built-in engine.
type volumeEngine struct {
	container.Engine
	dir string
}

func (e volumeEngine) OpenVolumeRoot(name string, create bool) (*os.Root, error) {
	if name == "" || strings.Contains(name, "/") || strings.HasPrefix(name, ".") {
		return nil, container.ErrNotFound
	}
	p := filepath.Join(e.dir, name)
	if create {
		if err := os.MkdirAll(p, 0o700); err != nil {
			return nil, err
		}
	} else if _, err := os.Stat(p); err != nil {
		return nil, container.ErrNotFound
	}
	return os.OpenRoot(p)
}

// dockerLike has no reachable volume files.
type dockerLike struct{ container.Engine }

func volumeSetup(t *testing.T) (*Manager, string) {
	m, st := setup(t)
	dir := t.TempDir()
	m.Engine = volumeEngine{dir: filepath.Join(dir, "volumes")}
	if _, err := st.EnsureVolumes(context.Background(), "ws", []string{"assets", "v"}); err != nil {
		t.Fatal(err)
	}
	return m, dir
}

func TestVolumeFilesRoundTrip(t *testing.T) {
	m, _ := volumeSetup(t)
	ctx := context.Background()
	n, err := m.Supply().WriteVolumeFile(ctx, "ws", "assets", "chars/hero.yaml", strings.NewReader("name: hero\n"))
	if err != nil || n != 11 {
		t.Fatalf("write: %d %v", n, err)
	}
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "assets", "music.ogg", strings.NewReader("OGG")); err != nil {
		t.Fatal(err)
	}
	list, err := m.Supply().ListVolumeFiles(ctx, "ws", "assets", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "chars" || !list[0].Dir || list[1].Name != "music.ogg" || list[1].Size != 3 {
		t.Fatalf("list: %+v", list)
	}
	f, fi, err := m.Supply().OpenVolumeFile(ctx, "ws", "assets", "chars/hero.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	f.Close()
	if string(b) != "name: hero\n" || fi.Name() != "hero.yaml" {
		t.Fatalf("read %q", b)
	}
	// Uploading again replaces the file.
	m.Supply().WriteVolumeFile(ctx, "ws", "assets", "music.ogg", strings.NewReader("OGG2"))
	if list, _ := m.Supply().ListVolumeFiles(ctx, "ws", "assets", "."); list[1].Size != 4 {
		t.Fatalf("after replace: %+v", list)
	}
	// The upload claimed the volume for the workspace: another one cannot
	// see it nor write to it.
	if _, err := m.Supply().ListVolumeFiles(ctx, "other", "assets", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("other workspace listed: %v", err)
	}
	if _, err := m.Supply().WriteVolumeFile(ctx, "other", "assets", "x", strings.NewReader("x")); err == nil {
		t.Fatal("other workspace wrote into the volume")
	}
	if _, _, err := m.Supply().OpenVolumeFile(ctx, "ws", "assets", "chars"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("opened a folder as a file: %v", err)
	}
}

func TestVolumeFilesStayInside(t *testing.T) {
	m, dir := volumeSetup(t)
	ctx := context.Background()
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "ok.txt", strings.NewReader("ok")); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(dir, "secret")
	os.WriteFile(secret, []byte("nope"), 0o600)
	os.Symlink(secret, filepath.Join(dir, "volumes", domain.VolumeDisk("ws", "v"), "link"))
	os.Symlink(dir, filepath.Join(dir, "volumes", domain.VolumeDisk("ws", "v"), "up"))

	for _, p := range []string{"../secret", "/../secret", "a/../../secret", "..", "../../", "a/.."} {
		if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", p, strings.NewReader("x")); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("write %q: %v, want invalid", p, err)
		}
		if _, _, err := m.Supply().OpenVolumeFile(ctx, "ws", "v", p); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("open %q: %v, want invalid", p, err)
		}
		if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", p, true); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("remove %q: %v, want invalid", p, err)
		}
		if _, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", p); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("list %q: %v, want invalid", p, err)
		}
	}
	// "/" is the volume's root, as for a program that mounts it.
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "/etc/passwd", strings.NewReader("mine")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "volumes", domain.VolumeDisk("ws", "v"), "etc", "passwd")); string(b) != "mine" {
		t.Fatalf("an absolute path went elsewhere: %q", b)
	}
	if list, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", "/etc"); err != nil || len(list) != 1 || list[0].Name != "passwd" {
		t.Fatalf("list /etc of the volume: %+v %v", list, err)
	}
	if list, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", "/"); err != nil || len(list) < 2 {
		t.Fatalf("list / of the volume: %+v %v", list, err)
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "/", true); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("remove the whole volume: %v", err)
	}
	// Links a container left in the volume lead nowhere outside it.
	if f, _, err := m.Supply().OpenVolumeFile(ctx, "ws", "v", "link"); err == nil {
		f.Close()
		t.Fatal("followed a link out of the volume")
	}
	if _, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", "up"); err == nil {
		t.Fatal("listed a folder outside the volume")
	}
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "up/secret", strings.NewReader("x")); err == nil {
		t.Fatal("wrote through a link out of the volume")
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "up/secret", false); err == nil {
		t.Fatal("deleted through a link out of the volume")
	}
	if b, _ := os.ReadFile(secret); string(b) != "nope" {
		t.Fatalf("secret changed: %q", b)
	}
	// Deleting the link removes the link, not what it points at.
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "up", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
}

func TestVolumeUploadLimit(t *testing.T) {
	m, dir := volumeSetup(t)
	m.VolumeUploadMax = 10
	ctx := context.Background()
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "a.bin", strings.NewReader("0123456789")); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "a.bin", strings.NewReader("0123456789X")); !errors.Is(err, supply.ErrVolumeFileTooLarge) {
		t.Fatalf("over the limit: %v", err)
	}
	// The old file is intact and nothing was left aside.
	if b, _ := os.ReadFile(filepath.Join(dir, "volumes", domain.VolumeDisk("ws", "v"), "a.bin")); string(b) != "0123456789" {
		t.Fatalf("file now %q", b)
	}
	if list, _ := m.Supply().ListVolumeFiles(ctx, "ws", "v", ""); len(list) != 1 {
		t.Fatalf("left behind: %+v", list)
	}
	if (&Manager{}).Supply().VolumeUploadLimit() != supply.DefaultVolumeUploadMax {
		t.Fatal("default limit")
	}
}

func TestVolumeRemove(t *testing.T) {
	m, _ := volumeSetup(t)
	ctx := context.Background()
	for _, p := range []string{"out/a.png", "out/b/c.png", "keep.txt"} {
		if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", p, strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "out", false); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("folder without recursive: %v", err)
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "out", true); err != nil {
		t.Fatal(err)
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "keep.txt", false); err != nil {
		t.Fatal(err)
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "keep.txt", false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing file: %v", err)
	}
	if err := m.Supply().RemoveVolumePath(ctx, "ws", "v", "", true); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("the volume root: %v", err)
	}
	if list, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", ""); err != nil || len(list) != 0 {
		t.Fatalf("after remove: %+v %v", list, err)
	}
}

func TestVolumeFilesNeedBuiltInEngine(t *testing.T) {
	m, st := setup(t)
	ctx := context.Background()
	st.EnsureVolumes(ctx, "ws", []string{"v"})
	m.Engine = dockerLike{}
	if _, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", ""); !errors.Is(err, supply.ErrVolumeFilesUnsupported) {
		t.Fatalf("docker: %v", err)
	}
	if _, err := m.Supply().WriteVolumeFile(ctx, "ws", "v", "a", strings.NewReader("x")); !errors.Is(err, supply.ErrVolumeFilesUnsupported) {
		t.Fatalf("docker write: %v", err)
	}
	// A claimed volume no container made yet is empty.
	m.Engine = volumeEngine{dir: t.TempDir()}
	if list, err := m.Supply().ListVolumeFiles(ctx, "ws", "v", ""); err != nil || len(list) != 0 {
		t.Fatalf("unmade volume: %+v %v", list, err)
	}
}
