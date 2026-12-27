package container

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// packStill marks, in what the helper writes, the end of the part made while
// programs work. It never leaves PackVolume.
const packStill = "CAPIVARAFLOW.still"

// PackVolume writes a named volume to w as a tar archive, names relative to
// the volume, as it is at one instant. A database copied file by file while it
// writes opens again, with wrong numbers. So what is at rest is copied while
// every program works; then the containers that write to the volume stand still
// for as long as it takes to set aside what changed since, which is little.
//
// It reads inside the containers' user namespace: files there belong to
// container users (a database's own user, mode 0700), which the capi local
// user outside cannot open. Owners in the archive are the container's.
func (n *Native) PackVolume(ctx context.Context, name string, w io.Writer) error {
	dir, err := n.VolumeDir(name)
	if err != nil {
		return err
	}
	aside, err := os.CreateTemp(n.root, "volume-*")
	if err != nil {
		return err
	}
	defer aside.Close()
	_ = os.Remove(aside.Name()) // it lasts as long as it is open

	archive, out := io.Pipe()
	in, word := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		out.CloseWithError(n.ids.helperIO(helperPack, dir, 0, 12*time.Hour, in, out))
	}()
	// Whatever happens the helper ends: nothing more is read, nothing said.
	defer func() {
		archive.Close()
		word.Close()
		<-done
	}()
	defer context.AfterFunc(ctx, func() { archive.Close() })()

	tw := tar.NewWriter(w)
	err = relayPack(archive, tw)
	if err == nil {
		err = n.setAside(name, aside, archive, word)
	}
	if err == nil {
		err = relayPack(aside, tw)
	}
	if err == nil {
		err = tw.Close()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// setAside keeps the second part of a volume's archive in a file while the
// programs stand still: w may be slow (it compresses), and they need not wait
// for it.
func (n *Native) setAside(volume string, aside *os.File, archive io.Reader, word io.WriteCloser) error {
	release := n.hold(volume)
	defer release()
	if _, err := word.Write([]byte{1}); err != nil {
		return err
	}
	word.Close()
	if _, err := io.Copy(aside, archive); err != nil {
		return err
	}
	_, err := aside.Seek(0, io.SeekStart)
	return err
}

// relayPack copies one part of the archive a helper writes: up to where it
// waits for the programs to stand still, or up to its end.
func relayPack(archive io.Reader, tw *tar.Writer) error {
	tr := tar.NewReader(archive)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if hdr.PAXRecords[packStill] != "" {
			return nil
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			return err
		}
	}
}

// stamp tells whether a file changed between two looks.
type stamp struct {
	mode         fs.FileMode
	size         int64
	mtime, ctime int64 // nanoseconds
	inode        uint64
}

func stampOf(info fs.FileInfo) stamp {
	s := stamp{mode: info.Mode(), size: info.Size(), mtime: info.ModTime().UnixNano()}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		s.ctime, s.inode = st.Ctim.Nano(), st.Ino
	}
	return s
}

// settled: the next write is sure to give it another time. The clock of files
// moves in steps, so two writes close together may leave the same time.
func (s stamp) settled(now time.Time) bool {
	return now.UnixNano()-max(s.mtime, s.ctime) > int64(2*time.Second)
}

// packTree (helper mode, inside the namespace) archives the tree under root.
// Only folders, regular files and links are kept. still returns once nobody
// writes to the tree; what a working container removes or shrinks before that
// does not break the archive.
func packTree(root string, w io.Writer, still func() error) error {
	if !filepath.IsAbs(root) {
		return fmt.Errorf("not an absolute path: %s", root)
	}
	tw := tar.NewWriter(w)
	sent := map[string]stamp{}
	err := walkVolume(root, func(rel string, info fs.FileInfo) error {
		s := stampOf(info)
		if info.Mode().IsRegular() && !s.settled(time.Now()) {
			return nil // it would be copied twice
		}
		sent[rel] = s
		return packEntry(tw, root, rel, info)
	})
	if err != nil {
		return err
	}
	if err := packMark(tw, "still", packStill); err != nil {
		return err
	}
	if err := errors.Join(tw.Flush(), still()); err != nil {
		return err
	}

	type entry struct {
		rel  string
		info fs.FileInfo
	}
	var changed []entry
	err = walkVolume(root, func(rel string, info fs.FileInfo) error {
		before, ok := sent[rel]
		now := stampOf(info)
		if !ok || before != now {
			changed = append(changed, entry{rel, info})
		}
		if ok && before.mode.Type() == now.mode.Type() {
			delete(sent, rel)
		}
		return nil
	})
	if err != nil {
		return err
	}
	// Left in sent: what is gone, or is now another kind of thing.
	for rel := range sent {
		if err := packMark(tw, rel, PackGone); err != nil {
			return err
		}
	}
	for _, e := range changed {
		if err := packEntry(tw, root, e.rel, e.info); err != nil {
			return err
		}
	}
	return tw.Close()
}

func packMark(tw *tar.Writer, rel, mark string) error {
	return tw.WriteHeader(&tar.Header{Name: filepath.ToSlash(rel), Typeflag: tar.TypeFifo, Format: tar.FormatPAX, PAXRecords: map[string]string{mark: "1"}})
}

// walkVolume visits what an archive keeps, a folder before what is in it.
func walkVolume(root string, visit func(rel string, info fs.FileInfo) error) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		info, err := d.Info()
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if t := info.Mode().Type(); t != 0 && t != fs.ModeDir && t != fs.ModeSymlink {
			return nil // sockets, devices, pipes
		}
		rel, err := filepath.Rel(root, p) // the volume's own folder is "."
		if err != nil {
			return err
		}
		return visit(rel, info)
	})
}

func packEntry(tw *tar.Writer, root, rel string, info fs.FileInfo) error {
	p := filepath.Join(root, rel)
	link := ""
	if info.Mode()&os.ModeSymlink != 0 {
		var err error
		if link, err = os.Readlink(p); err != nil {
			return nil
		}
	}
	hdr, err := tar.FileInfoHeader(info, link)
	if err != nil {
		return err
	}
	hdr.Name = filepath.ToSlash(rel)
	if info.IsDir() {
		hdr.Name += "/"
	}
	hdr.Uname, hdr.Gname = "", ""
	if !info.Mode().IsRegular() {
		return tw.WriteHeader(hdr)
	}
	f, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	n, err := io.CopyN(tw, f, hdr.Size)
	if err == io.EOF {
		// The file shrank: pad so the archive stays valid.
		_, err = tw.Write(make([]byte, hdr.Size-n))
	}
	return err
}
