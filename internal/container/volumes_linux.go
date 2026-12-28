//go:build linux

package container

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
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
		v.SizeMB = float64(n.volumeBytes(ctx, filepath.Join(dir, e.Name()))) / (1 << 20)
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// volumeSizeTTL is how long a size measured by the helper is reused: it costs
// a process, and lists are read often.
const volumeSizeTTL = 15 * time.Second

type volumeSize struct {
	bytes int64
	at    time.Time
}

// sizeCache keeps the sizes measured from inside the namespace for a moment.
type sizeCache struct {
	mu    sync.Mutex
	sizes map[string]volumeSize
}

// get answers the size of path: the one measured a moment ago, or a new
// measure. seen is what the server could count by itself: a measure that
// fails, or that finds less, gives way to it.
func (c *sizeCache) get(path string, seen int64, measure func() (int64, error)) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.sizes[path]; ok && time.Since(v.at) < volumeSizeTTL {
		return v.bytes
	}
	inside, err := measure()
	if err != nil || inside < seen {
		return seen
	}
	if c.sizes == nil {
		c.sizes = map[string]volumeSize{}
	}
	c.sizes[path] = volumeSize{bytes: inside, at: time.Now()}
	return inside
}

// volumeBytes adds up the files of a volume. A container user other than root
// (a database's own) keeps folders only it may read; the server then counts
// from inside the containers' namespace, where root reads them all. Without
// that, such a volume read as empty and its size limit was never noticed.
func (n *Native) volumeBytes(ctx context.Context, path string) int64 {
	size, complete := treeBytes(ctx, path)
	if complete || !n.ids.Multi() {
		return size
	}
	return n.sizes.get(path, size, func() (int64, error) { return n.insideBytes(path) })
}

// insideBytes adds up the files under path from inside the containers'
// namespace.
func (n *Native) insideBytes(path string) (int64, error) {
	var out bytes.Buffer
	if err := n.ids.helperIO(helperSize, path, 0, time.Minute, nil, &out); err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(out.String()), 10, 64)
}

// treeBytes adds up the regular files under dir and says whether it could
// read all of it (false when a folder or a file refused).
func treeBytes(ctx context.Context, dir string) (size int64, complete bool) {
	complete = true
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			complete = false
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return ctx.Err()
		}
		if d.Type().IsRegular() {
			fi, err := d.Info()
			if err != nil {
				complete = false
				return ctx.Err()
			}
			size += onDisk(fi)
		}
		return ctx.Err()
	})
	return size, complete
}

// onDisk is the room a file takes: a file with holes takes less than its
// length.
func onDisk(fi fs.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return min(fi.Size(), st.Blocks*512)
	}
	return fi.Size()
}

// RemoveVolume deletes a named volume and its files, unless a container, or a
// helper beside one, mounts it.
func (n *Native) RemoveVolume(ctx context.Context, name string) error {
	if !nameRe.MatchString(name) {
		return ErrNotFound
	}
	path := filepath.Join(n.root, "volumes", name)
	if _, err := os.Stat(path); err != nil {
		return ErrNotFound
	}
	mounted := func(ms []Mount) bool {
		return slices.ContainsFunc(ms, func(m Mount) bool { return m.Source == path })
	}
	n.mu.Lock()
	for _, c := range n.ctrs {
		if mounted(c.Spec.Mounts) || slices.ContainsFunc(c.Spec.Helpers, func(h Helper) bool { return mounted(h.Mounts) }) {
			n.mu.Unlock()
			return ErrVolumeInUse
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
