package backup

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Restore puts a backup back into dataDir. The server must be stopped. What
// the backup replaces is moved to dataDir/before-restore-<time> first (not
// deleted), and that folder is returned. Volumes the backup does not hold are
// left as they are.
func Restore(file, dataDir, volumesDir string) (*Manifest, string, error) {
	man, err := ReadManifest(file)
	if err != nil {
		return nil, "", err
	}
	aside := filepath.Join(dataDir, "before-restore-"+time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(aside, 0o700); err != nil {
		return man, "", err
	}
	move := func(src, dst string) error {
		if _, err := os.Lstat(src); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		return os.Rename(src, dst)
	}
	var targets []string
	if man.Database == "included" {
		targets = append(targets, "capivaraflow.db", "capivaraflow.db-wal", "capivaraflow.db-shm")
	}
	targets = append(targets, "userdata")
	targets = append(targets, copied...)
	for _, t := range targets {
		if err := move(filepath.Join(dataDir, t), filepath.Join(aside, t)); err != nil {
			return man, aside, fmt.Errorf("moving the current %s aside: %w", t, err)
		}
	}
	if volumesDir != "" {
		for _, v := range man.Volumes {
			if err := move(filepath.Join(volumesDir, v), filepath.Join(aside, "volumes", v)); err != nil {
				return man, aside, fmt.Errorf("moving the current volume %s aside: %w", v, err)
			}
		}
	}
	if err := extract(file, dataDir, volumesDir); err != nil {
		return man, aside, err
	}
	return man, aside, nil
}

// destination maps an archive entry to where it goes, or "" to skip it.
func destination(name, dataDir, volumesDir string) (string, error) {
	clean := path.Clean(name)
	if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("unsafe path in backup: %q", name)
	}
	top, rest, _ := strings.Cut(clean, "/")
	switch {
	case clean == "manifest.json":
		return "", nil
	case clean == "capivaraflow.db" || top == "userdata" || top == "acme" || top == "modules" || top == "media":
		return filepath.Join(dataDir, filepath.FromSlash(clean)), nil
	case top == "volumes" && rest != "":
		if volumesDir == "" {
			return "", nil
		}
		return filepath.Join(volumesDir, filepath.FromSlash(rest)), nil
	}
	return "", nil
}

// split names the folder an entry is written through (the data directory,
// or one volume's folder) and the entry's path inside it.
func split(dst, dataDir, volumesDir string) (base, rel string, err error) {
	if volumesDir != "" {
		if r, err := filepath.Rel(volumesDir, dst); err == nil && r != "." && !strings.HasPrefix(r, "..") {
			v, rest, _ := strings.Cut(r, string(filepath.Separator))
			if rest == "" {
				rest = "."
			}
			return filepath.Join(volumesDir, v), rest, nil
		}
	}
	r, err := filepath.Rel(dataDir, dst)
	if err != nil || r == "." || strings.HasPrefix(r, "..") {
		return "", "", fmt.Errorf("unsafe path in backup: %q", dst)
	}
	return dataDir, r, nil
}

// extract writes the archive's entries through an os.Root of the data
// directory or of each volume, so no entry, and no link the archive made
// earlier, can lead a write outside them (volumes/v/l -> /etc followed by
// volumes/v/l/passwd is refused).
func extract(file, dataDir, volumesDir string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	roots := map[string]*os.Root{}
	defer func() {
		for _, r := range roots {
			r.Close()
		}
	}()
	open := func(base string) (*os.Root, error) {
		if r, ok := roots[base]; ok {
			return r, nil
		}
		if err := os.MkdirAll(base, 0o700); err != nil {
			return nil, err
		}
		r, err := os.OpenRoot(base)
		if err != nil {
			return nil, err
		}
		roots[base] = r
		return r, nil
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		dst, err := destination(hdr.Name, dataDir, volumesDir)
		if err != nil {
			return err
		}
		if dst == "" {
			continue
		}
		base, rel, err := split(dst, dataDir, volumesDir)
		if err != nil {
			return err
		}
		root, err := open(base)
		if err != nil {
			return err
		}
		mode := os.FileMode(hdr.Mode) & os.ModePerm
		if err := place(root, rel, mode, hdr, tr); err != nil {
			return fmt.Errorf("restoring %s: %w", hdr.Name, err)
		}
	}
}

// place writes one entry inside root.
func place(root *os.Root, rel string, mode os.FileMode, hdr *tar.Header, body io.Reader) error {
	parent := filepath.Dir(rel)
	switch hdr.Typeflag {
	case tar.TypeDir:
		if err := root.MkdirAll(rel, mode|0o700); err != nil {
			return err
		}
	case tar.TypeReg:
		if err := root.MkdirAll(parent, 0o700); err != nil {
			return err
		}
		// A link left at this name would be followed by the open: remove it.
		if fi, err := root.Lstat(rel); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			_ = root.Remove(rel)
		}
		out, err := root.OpenFile(rel, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, body)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	case tar.TypeSymlink:
		// Links inside volumes point within the container's own tree;
		// they are recreated as they were, never followed here.
		if err := root.MkdirAll(parent, 0o700); err != nil {
			return err
		}
		_ = root.Remove(rel)
		return root.Symlink(hdr.Linkname, rel)
	default:
		return nil
	}
	_ = root.Chtimes(rel, hdr.ModTime, hdr.ModTime)
	return nil
}
