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

	"capivaraflow/internal/container"
	"capivaraflow/internal/oci"
)

// Restore puts a backup back into dataDir. The server must be stopped. What
// the backup replaces is moved to dataDir/before-restore-<time> first (not
// deleted), and that folder is returned. Volumes the backup does not hold are
// left as they are, and so are images. The whole file is read before anything
// is touched, so a damaged backup changes nothing. Then the containers that
// use its volumes stop: none goes on with a folder that was moved.
func Restore(file, dataDir, volumesDir string, tools Tools) (*Manifest, string, error) {
	vols := tools.Volumes
	man, err := ReadManifest(file)
	if err != nil {
		return nil, "", err
	}
	for _, v := range man.Volumes {
		if v == "" || v == "." || v == ".." || strings.ContainsAny(v, `/\`) {
			return man, "", fmt.Errorf("unsafe volume name in backup: %q", v)
		}
	}
	if err := verify(file); err != nil {
		return man, "", fmt.Errorf("the backup is damaged, nothing was changed: %w", err)
	}
	if tools.Release != nil && volumesDir != "" && len(man.Volumes) > 0 {
		if err := tools.Release(man.Volumes); err != nil {
			return man, "", fmt.Errorf("the programs that use the volumes could not be stopped, nothing was changed: %w", err)
		}
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return man, "", err
	}
	// A folder of its own for each restore, also within the same second.
	stamp := filepath.Join(dataDir, "before-restore-"+time.Now().Format("20060102-150405"))
	aside := stamp
	for i := 2; ; i++ {
		err := os.Mkdir(aside, 0o700)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return man, "", err
		}
		aside = fmt.Sprintf("%s-%d", stamp, i)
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
	moveVolume := move
	if vols != nil {
		moveVolume = func(src, dst string) error {
			if _, err := os.Lstat(src); errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
				return err
			}
			return vols.Move(src, dst)
		}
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
			if err := moveVolume(filepath.Join(volumesDir, v), filepath.Join(aside, "volumes", v)); err != nil {
				return man, aside, fmt.Errorf("moving the current volume %s aside: %w", v, err)
			}
		}
	}
	if tools.Images != nil {
		if err := keepNames(tools.Images.Root(), filepath.Join(aside, "images")); err != nil {
			return man, aside, fmt.Errorf("copying the names of the current images aside: %w", err)
		}
	}
	if err := extract(file, dataDir, volumesDir, tools); err != nil {
		return man, aside, err
	}
	return man, aside, nil
}

// Tools are what a restore needs of the container engine.
type Tools struct {
	Volumes VolumeTools // nil: every file belongs to the server's own user
	Images  *oci.Store  // nil: the backup's images are left out
	// Release stops the containers that use one of these volumes; nil when
	// none can be running.
	Release func(volumes []string) error
}

// VolumeTools moves and writes volumes whose files belong to users that only
// exist inside containers, which the server's own user cannot do by itself
// (container.VolumeRestorer).
type VolumeTools interface {
	Move(src, dst string) error
	// Unpack writes a tar archive (names relative to the volume) into dir.
	Unpack(dir string, archive io.Reader) error
}

// verify reads a backup to its end: a truncated or corrupt one fails here.
func verify(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		if _, err := tr.Next(); err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		if _, err := io.Copy(io.Discard, tr); err != nil {
			return err
		}
	}
	_, err = io.Copy(io.Discard, gz) // up to the checksum
	return err
}

// stream hands entries, one by one, to what reads them as an archive.
type stream struct {
	what string
	tw   *tar.Writer
	pw   *io.PipeWriter
	done chan error
}

func newStream(what string, read func(io.Reader) error) *stream {
	pr, pw := io.Pipe()
	s := &stream{what: what, tw: tar.NewWriter(pw), pw: pw, done: make(chan error, 1)}
	go func() {
		err := read(pr)
		if err != nil {
			pr.CloseWithError(err)
		} else {
			pr.Close()
		}
		s.done <- err
	}()
	return s
}

func (s *stream) add(hdr *tar.Header, body io.Reader) error {
	if err := s.tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := io.Copy(s.tw, body)
	return err
}

// close ends the archive and says how reading it went.
func (s *stream) close() error {
	err := errors.Join(s.tw.Close(), s.pw.Close())
	if rerr := <-s.done; rerr != nil {
		err = rerr // the cause of any broken pipe
	}
	if err != nil {
		return fmt.Errorf("restoring %s: %w", s.what, err)
	}
	return nil
}

// volumeStream hands a volume's entries to VolumeTools.
type volumeStream struct {
	*stream
	name string
}

func openVolume(vols VolumeTools, volumesDir, name string) (*volumeStream, error) {
	dir := filepath.Join(volumesDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &volumeStream{name: name, stream: newStream("volume "+name, func(archive io.Reader) error { return vols.Unpack(dir, archive) })}, nil
}

func (s *volumeStream) add(rel string, hdr *tar.Header, body io.Reader) error {
	h := *hdr
	h.Name = rel
	if h.Typeflag == tar.TypeDir {
		h.Name += "/"
		if rel == "." && h.ModTime.Unix() <= 0 {
			// Backups of 0.1.65 and before did not hold the volume's own
			// folder, only a placeholder: it stays as volumes are made.
			return nil
		}
	}
	return s.stream.add(&h, body)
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
func extract(file, dataDir, volumesDir string, tools Tools) (err error) {
	vols := tools.Volumes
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
	var vol *volumeStream
	endVolume := func() error {
		if vol == nil {
			return nil
		}
		v := vol
		vol = nil
		return v.close()
	}
	images := &imageReader{store: tools.Images}
	defer func() {
		for _, end := range []func() error{endVolume, images.close} {
			if cerr := end(); err == nil {
				err = cerr
			}
		}
	}()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if rest, ok := strings.CutPrefix(hdr.Name, imagesDir); ok {
			if tools.Images != nil {
				if err := images.entry(rest, hdr, tr); err != nil {
					return err
				}
			}
			continue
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
		if vols != nil && base != dataDir {
			if name := filepath.Base(base); vol == nil || vol.name != name {
				if err := endVolume(); err != nil {
					return err
				}
				if vol, err = openVolume(vols, volumesDir, name); err != nil {
					return err
				}
			}
			if err := vol.add(filepath.ToSlash(rel), hdr, tr); err != nil {
				return err
			}
			continue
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
	if hdr.PAXRecords[container.PackGone] != "" {
		return root.RemoveAll(rel)
	}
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
