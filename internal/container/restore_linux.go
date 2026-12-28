package container

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"capivaraflow/internal/signals"
)

// VolumeRestorer puts archived volumes back while no engine runs (the
// offline restore). It works inside the containers' user namespace, so files
// get back the owners they had in the containers, and folders that only a
// container user may touch can be moved.
type VolumeRestorer struct{ ids *idMap }

// NewVolumeRestorer returns nil when containers have a single user here:
// every file then belongs to the server's user, and nothing special is needed.
func NewVolumeRestorer() *VolumeRestorer {
	ids, _ := detectIDMap()
	if !ids.Multi() || ids.helper(helperIDs, "", 0, 10*time.Second) != nil {
		return nil
	}
	return &VolumeRestorer{ids: ids}
}

// Move renames a volume's folder.
func (r *VolumeRestorer) Move(src, dst string) error {
	if strings.Contains(src+dst, "\n") || !filepath.IsAbs(src) || !filepath.IsAbs(dst) {
		return fmt.Errorf("cannot move %q to %q", src, dst)
	}
	return r.ids.helper(helperMove, src+"\n"+dst, 0, time.Minute)
}

// Unpack writes an archive made by PackVolume into dir, which exists.
func (r *VolumeRestorer) Unpack(dir string, archive io.Reader) error {
	return r.ids.helperIO(helperRestore, dir, 0, 12*time.Hour, archive, io.Discard)
}

// StopUsing stops the containers under root that use one of the volumes, as
// Stop does, and returns their names. It is for a restore: the server does
// not run then and its containers go on without it, so they would keep the
// folders the restore moves aside. The server starts them again.
func StopUsing(root string, volumes []string) ([]string, error) {
	here, err := os.Stat(filepath.Join(root, "volumes"))
	if err != nil {
		return nil, nil // none was made here yet
	}
	runs, err := os.ReadDir(filepath.Join(root, "run"))
	if err != nil {
		return nil, err
	}
	// A mount names its volume, or has the volume's folder in its place.
	uses := func(ms []Mount) bool {
		return slices.ContainsFunc(ms, func(m Mount) bool {
			name := filepath.Base(m.Source)
			if name != m.Source {
				if dir, err := os.Stat(filepath.Dir(m.Source)); err != nil || !os.SameFile(dir, here) {
					return false // a folder of the server
				}
			}
			return slices.Contains(volumes, name)
		})
	}
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		names []string
		errs  []error
	)
	for _, run := range runs {
		var c nativeState
		raw, err := os.ReadFile(filepath.Join(root, "run", run.Name(), "state.json"))
		if err != nil || json.Unmarshal(raw, &c) != nil || c.Info.Pid == 0 {
			continue
		}
		if !uses(c.Spec.Mounts) && !slices.ContainsFunc(c.Spec.Helpers, func(h Helper) bool { return uses(h.Mounts) }) {
			continue
		}
		// The server may have been given its data folder by another path.
		alive := func() bool { return isInit(c.Info.Pid, filepath.Join("run", run.Name())) }
		if !alive() {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := endInit(c.Info.Pid, alive, c.Info.StopSignal, stopTimeout(-1, c.Spec))
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, fmt.Errorf("container %s: %w", c.Info.Name, err))
				return
			}
			names = append(names, c.Info.Name)
		}()
	}
	wg.Wait()
	slices.Sort(names)
	return names, errors.Join(errs...)
}

// endInit ends a container by its init's process alone: the stop signal, its
// time to end, then SIGKILL, which also ends a paused one.
func endInit(pid int, alive func() bool, signal string, timeout time.Duration) error {
	sig, err := signals.Parse(signal)
	if err != nil {
		sig = signals.Default
	}
	ended := func(within time.Duration) bool {
		for end := time.Now().Add(within); alive(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				return false
			}
		}
		return true
	}
	if syscall.Kill(pid, sig) == nil && ended(timeout) {
		return nil
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	if !ended(10 * time.Second) {
		return errors.New("it did not stop")
	}
	return nil
}

// restoreTree (helper mode, inside the namespace) writes the archive r into
// dir with each entry's owner and mode. Everything goes through an os.Root,
// so no entry, and no link made by an earlier one, leads outside dir.
func restoreTree(dir string, r io.Reader) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	// Writing into a folder changes its time: folders get theirs at the end.
	var folders []*tar.Header
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if err := restoreEntry(root, hdr, tr); err != nil {
			return fmt.Errorf("%s: %w", hdr.Name, err)
		}
		if hdr.Typeflag == tar.TypeDir {
			folders = append(folders, hdr)
		}
	}
	for i := len(folders) - 1; i >= 0; i-- {
		_ = root.Chtimes(filepath.Clean(folders[i].Name), folders[i].ModTime, folders[i].ModTime)
	}
	return nil
}

func restoreEntry(root *os.Root, hdr *tar.Header, body io.Reader) error {
	name := filepath.Clean(hdr.Name)
	if hdr.PAXRecords[PackGone] != "" {
		return root.RemoveAll(name)
	}
	if parent := filepath.Dir(name); parent != "." {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	// A link left at this name would be followed: remove it.
	if fi, err := root.Lstat(name); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		_ = root.Remove(name)
	}
	switch hdr.Typeflag {
	case tar.TypeDir:
		if err := root.MkdirAll(name, 0o700); err != nil {
			return err
		}
	case tar.TypeReg:
		f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, body)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
	case tar.TypeSymlink:
		if err := root.Symlink(hdr.Linkname, name); err != nil {
			return err
		}
		return owned(root.Lchown(name, hdr.Uid, hdr.Gid), hdr)
	default:
		return nil
	}
	if err := owned(root.Lchown(name, hdr.Uid, hdr.Gid), hdr); err != nil {
		return err
	}
	const kept = os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky
	if err := root.Chmod(name, hdr.FileInfo().Mode()&kept); err != nil { // after the owner: a new one clears bits
		return err
	}
	if hdr.Typeflag == tar.TypeReg {
		_ = root.Chtimes(name, hdr.ModTime, hdr.ModTime)
	}
	return nil
}

func owned(err error, hdr *tar.Header) error {
	if err != nil {
		return fmt.Errorf("giving it to user %d, group %d (is the range in /etc/subuid and /etc/subgid as large as where the backup was made?): %w", hdr.Uid, hdr.Gid, err)
	}
	return nil
}
