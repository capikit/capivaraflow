package container

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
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
