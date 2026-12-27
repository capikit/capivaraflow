package oci

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// Taking images from one store to another: a backup carries the ones made on
// its server, which no registry has.

// Copy is a stored image as another store takes it. Its layers travel apart
// (PackDiff, PutLayer) and come first.
type Copy struct {
	Image
	// Names are the full names the image was given here, each with the
	// workspaces that may use it (none: all of them).
	Names map[string][]string `json:"names"`
}

// Layer says what a stored layer is.
type Layer struct {
	ID   string `json:"diffId"`
	Size int64  `json:"size"`
	// Built: it came from an image build here, so its ID says nothing about
	// what is in it.
	Built bool `json:"built,omitempty"`
}

var (
	digestRe  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	imageIDRe = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Layer returns what the store knows of a layer it has.
func (s *Store) Layer(id string) (Layer, error) {
	if !s.HasLayer(id) {
		return Layer{}, fmt.Errorf("layer %s: %w", id, ErrNotFound)
	}
	raw, err := os.ReadFile(filepath.Join(s.layerDir(id), "layer.json"))
	if err != nil {
		return Layer{}, err
	}
	var l Layer
	return l, json.Unmarshal(raw, &l)
}

// MadeHere picks, among the images called names, those made on this server.
// Names that are not here, and images a registry has, are left out.
func (s *Store) MadeHere(names []string) ([]Copy, error) {
	refs, err := s.refs()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	records, err := s.accessLocked()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var out []Copy
	for _, name := range names {
		img, err := s.Get(name)
		if err != nil || len(img.Layers) == 0 || slices.ContainsFunc(out, func(c Copy) bool { return c.ID == img.ID }) {
			continue
		}
		// Images made before records were kept show it in their layers.
		here := slices.ContainsFunc(img.Layers, func(id string) bool { l, err := s.Layer(id); return err == nil && l.Built })
		c := Copy{Image: img, Names: map[string][]string{}}
		for ref, id := range refs {
			a := records[ref]
			if id != img.ID || a != nil && !a.Local {
				continue
			}
			var scopes []string // no record: open to every workspace
			if a != nil {
				here, scopes = true, a.Scopes
			}
			c.Names[ref] = scopes
		}
		if here {
			out = append(out, c)
		}
	}
	return out, nil
}

// PutLayer stores a layer another store packed (PackDiff). One that is here
// already stays as it is.
func (s *Store) PutLayer(l Layer, archive io.Reader) error {
	if !digestRe.MatchString(l.ID) {
		return fmt.Errorf("bad layer id %q", l.ID)
	}
	lock := s.refLock("layer:" + l.ID)
	lock.Lock()
	defer lock.Unlock()
	if s.HasLayer(l.ID) {
		_, err := io.Copy(io.Discard, archive)
		return err
	}
	tmp, err := s.ScratchDir("layer-")
	if err != nil {
		return err
	}
	defer s.RemoveTree(tmp)
	dir := filepath.Join(tmp, "fs")
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	if err := s.Unpack(dir, archive, nil); err != nil {
		return err
	}
	meta, _ := json.Marshal(layerMeta{DiffID: l.ID, Size: l.Size, Created: time.Now().UTC(), Built: l.Built})
	if err := os.WriteFile(filepath.Join(tmp, "layer.json"), meta, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.layerDir(l.ID))
}

// Receive records an image of another store under the names it had there,
// once its layers are here. A name that is in use passes to it.
func (s *Store) Receive(c Copy) error {
	if !imageIDRe.MatchString(c.ID) {
		return fmt.Errorf("bad image id %q", c.ID)
	}
	for _, l := range c.Layers {
		if !digestRe.MatchString(l) || !s.HasLayer(l) {
			return fmt.Errorf("image %s: layer %s: %w", shortID(c.ID), l, ErrNotFound)
		}
	}
	img := c.Image
	img.Refs = nil
	if err := s.writeImage(img); err != nil {
		return err
	}
	for name, scopes := range c.Names {
		ref, err := ParseReference(name)
		if err != nil {
			return err
		}
		if err := errors.Join(s.tag(ref, c.ID), s.built(ref.String(), scopes...)); err != nil {
			return err
		}
	}
	return nil
}

// PackDiff writes the layer unpacked in dir as a plain layer archive, the
// opposite of ApplyDiff: what the layer deletes is a whiteout again, and a
// file with several names is stored once.
func PackDiff(dir string, w io.Writer) error {
	tw := tar.NewWriter(w)
	named := map[fileID]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		return packDiffEntry(tw, p, filepath.ToSlash(rel), info, named)
	})
	return errors.Join(err, tw.Close())
}

func packDiffEntry(tw *tar.Writer, p, rel string, info fs.FileInfo, named map[fileID]string) error {
	mark := func(name string) error {
		return tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o600, Format: tar.FormatPAX})
	}
	if IsWhiteout(p, info) {
		return mark(path.Join(path.Dir(rel), whPrefix+path.Base(rel)))
	}
	link := ""
	switch info.Mode().Type() {
	case 0, fs.ModeDir, fs.ModeNamedPipe:
	case fs.ModeSymlink:
		var err error
		if link, err = os.Readlink(p); err != nil {
			return err
		}
	default:
		return nil // a layer keeps no devices nor sockets
	}
	hdr, err := tar.FileInfoHeader(info, link)
	if err != nil {
		return err
	}
	hdr.Name, hdr.Format, hdr.Uname, hdr.Gname = rel, tar.FormatPAX, "", ""
	hdr.AccessTime, hdr.ChangeTime = time.Time{}, time.Time{}
	if info.IsDir() {
		hdr.Name += "/"
	}
	if id, several := fileIDOf(info); several && info.Mode().IsRegular() {
		if first, ok := named[id]; ok {
			hdr.Typeflag, hdr.Linkname, hdr.Size = tar.TypeLink, first, 0
			return tw.WriteHeader(hdr)
		}
		named[id] = rel
	}
	hdr.PAXRecords = map[string]string{}
	for name, value := range xattrs(p) {
		if xattrAllowed(name) {
			hdr.PAXRecords[paxXattr+name] = value
		}
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	if info.IsDir() && IsOpaque(p) {
		return mark(path.Join(rel, whOpaque))
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(tw, f)
	return err
}
