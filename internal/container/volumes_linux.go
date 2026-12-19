//go:build linux

package container

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Volumes lists the built-in engine's named volumes with their size.
func (n *Native) Volumes(ctx context.Context) ([]VolumeInfo, error) {
	dir := filepath.Join(n.root, "volumes")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []VolumeInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]VolumeInfo, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		v := VolumeInfo{Name: e.Name()}
		if fi, err := e.Info(); err == nil {
			v.Created = fi.ModTime()
		}
		var size int64
		_ = filepath.WalkDir(filepath.Join(dir, e.Name()), func(_ string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if fi, err := d.Info(); err == nil {
					size += fi.Size()
				}
			}
			return ctx.Err()
		})
		v.SizeMB = float64(size) / (1 << 20)
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// RemoveVolume deletes a named volume and its files, unless a container mounts it.
func (n *Native) RemoveVolume(ctx context.Context, name string) error {
	if !nameRe.MatchString(name) {
		return ErrNotFound
	}
	path := filepath.Join(n.root, "volumes", name)
	if _, err := os.Stat(path); err != nil {
		return ErrNotFound
	}
	n.mu.Lock()
	for _, c := range n.ctrs {
		for _, m := range c.Spec.Mounts {
			if m.Source == path {
				n.mu.Unlock()
				return ErrVolumeInUse
			}
		}
	}
	n.mu.Unlock()
	// A container user other than root (a database's own) owns files here:
	// only root of the containers' namespace may remove them.
	return n.removeTree(path)
}

// OpenVolumeFile opens a file inside a named volume. os.OpenInRoot keeps the
// path and any link a container left there inside the volume.
func (n *Native) OpenVolumeFile(name, path string) (*os.File, error) {
	if !nameRe.MatchString(name) {
		return nil, ErrNotFound
	}
	f, err := os.OpenInRoot(filepath.Join(n.root, "volumes", name), strings.TrimPrefix(filepath.Clean("/"+path), "/"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}

// OpenVolumeRoot opens a named volume as an os.Root, so every path used
// through it, links included, stays inside the volume. create makes the
// volume first when it does not exist yet (as mounting it would).
func (n *Native) OpenVolumeRoot(name string, create bool) (*os.Root, error) {
	var dir string
	var err error
	if create {
		dir, err = n.EnsureVolume(name)
	} else {
		dir, err = n.VolumeDir(name)
	}
	if err != nil {
		return nil, err
	}
	return os.OpenRoot(dir)
}

// EnsureVolume returns the directory of a named volume, creating the volume
// when it does not exist yet (as mounting it in a container would).
// volumeDir is a volume's folder for a container to mount: one made now
// is open to every user of the container (EnsureVolume); one that exists
// keeps the mode its containers gave it.
func (n *Native) volumeDir(name string) (string, error) {
	dir := filepath.Join(n.root, "volumes", name)
	if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
		return dir, nil
	}
	return n.EnsureVolume(name)
}

func (n *Native) EnsureVolume(name string) (string, error) {
	if !nameRe.MatchString(name) {
		return "", fmt.Errorf("volume name %q is invalid (use letters, digits, . _ -)", name)
	}
	dir := filepath.Join(n.root, "volumes", name)
	// Open to every user of the container (a web server's worker is not
	// root), as a container tool makes them: the engine's own folder
	// (0700) keeps other users of the server out.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	_ = os.Chmod(dir, 0o755)
	return dir, nil
}

// VolumeDir is the directory of a named volume on the server.
func (n *Native) VolumeDir(name string) (string, error) {
	if !nameRe.MatchString(name) {
		return "", ErrNotFound
	}
	dir := filepath.Join(n.root, "volumes", name)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", ErrNotFound
	}
	return dir, nil
}
