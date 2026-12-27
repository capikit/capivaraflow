package backup

import (
	"archive/tar"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"capivaraflow/internal/oci"
)

// Images in a backup: only those made on the server, which no registry has.
//
//	images/layers/<digest>/layer.json  what the layer is
//	images/layers/<digest>/fs/…        its files, as in a layer archive
//	images/images.json                 the images made of those layers, last
//
// Layers that images share are stored once.
const (
	imagesDir  = "images/"
	imagesList = imagesDir + "images.json"
	layersDir  = imagesDir + "layers/"
	layerInfo  = "layer.json"
	layerFiles = "fs/"
	// maxImagesJSON is what a restore reads of a list into memory.
	maxImagesJSON = 32 << 20
)

// ImageSource gives the images a backup carries (the container engine and
// the definitions that use its images).
type ImageSource interface {
	// Made lists the images made on this server that something uses.
	Made(ctx context.Context) ([]oci.Copy, error)
	// Layer says what a layer of theirs is and PackLayer writes it as a layer
	// archive; oci.ErrNotFound when it is gone.
	Layer(id string) (oci.Layer, error)
	PackLayer(ctx context.Context, id string, w io.Writer) error
}

// addImages writes the images into the backup. One removed since they were
// listed is left out.
func (m *Manager) addImages(ctx context.Context, tw *tar.Writer, images []oci.Copy) error {
	packed := map[string]bool{}
	var whole []oci.Copy
	for _, img := range images {
		err := m.addLayers(ctx, tw, img, packed)
		switch {
		case errors.Is(err, oci.ErrNotFound):
			m.Log.Warn("an image was removed while the backup was made, and is not in it", "image", imageName(img), "error", err)
		case err != nil:
			return fmt.Errorf("image %s: %w", imageName(img), err)
		default:
			whole = append(whole, img)
		}
	}
	return addJSON(tw, imagesList, whole)
}

func (m *Manager) addLayers(ctx context.Context, tw *tar.Writer, img oci.Copy, packed map[string]bool) error {
	for _, id := range img.Layers {
		if packed[id] {
			continue
		}
		l, err := m.Images.Layer(id)
		if err != nil {
			return err
		}
		dir := layersDir + strings.TrimPrefix(id, "sha256:") + "/"
		if err := addJSON(tw, dir+layerInfo, l); err != nil {
			return err
		}
		err = relay(ctx, tw, func(w io.Writer) error { return m.Images.PackLayer(ctx, id, w) }, func(hdr *tar.Header) { hdr.Name = dir + layerFiles + hdr.Name })
		if err != nil {
			return err
		}
		packed[id] = true
	}
	return nil
}

func addJSON(tw *tar.Writer, name string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(raw)), ModTime: time.Now(), Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	_, err = tw.Write(raw)
	return err
}

// imageName is the first of an image's names, or its id.
func imageName(img oci.Copy) string {
	if len(img.Refs) > 0 {
		return img.Refs[0]
	}
	return "sha256:" + img.ID
}

func imageNames(images []oci.Copy) []string {
	var out []string
	for _, img := range images {
		out = append(out, imageName(img))
	}
	slices.Sort(out)
	return out
}

// imageReader puts the images of a backup into a store, as their entries come.
type imageReader struct {
	store *oci.Store
	id    string // the layer being written, and its stream
	layer *stream
}

// entry takes one entry whose name (after images/) is rest.
func (r *imageReader) entry(rest string, hdr *tar.Header, body io.Reader) error {
	if rest == strings.TrimPrefix(imagesList, imagesDir) {
		if err := r.close(); err != nil {
			return err
		}
		var images []oci.Copy
		if err := readJSON(body, &images); err != nil {
			return fmt.Errorf("the images of the backup: %w", err)
		}
		for _, img := range images {
			if err := r.store.Receive(img); err != nil {
				return fmt.Errorf("restoring image %s: %w", imageName(img), err)
			}
		}
		return nil
	}
	rest, isLayer := strings.CutPrefix(rest, strings.TrimPrefix(layersDir, imagesDir))
	id, file, _ := strings.Cut(rest, "/")
	if sum, err := hex.DecodeString(id); !isLayer || err != nil || len(sum) != 32 {
		return nil // something a newer version keeps
	}
	if file == layerInfo {
		if err := r.close(); err != nil {
			return err
		}
		var l oci.Layer
		if err := readJSON(body, &l); err != nil {
			return fmt.Errorf("layer %s of the backup: %w", id, err)
		}
		if l.ID != "sha256:"+id {
			return fmt.Errorf("layer %s of the backup is described as another, %q", id, l.ID)
		}
		r.id, r.layer = id, newStream("layer "+id[:12], func(archive io.Reader) error { return r.store.PutLayer(l, archive) })
		return nil
	}
	name, ok := strings.CutPrefix(file, layerFiles)
	if !ok || r.id != id {
		return nil
	}
	h := *hdr
	h.Name = name
	return r.layer.add(&h, body)
}

// close ends the layer being written.
func (r *imageReader) close() error {
	if r.layer == nil {
		return nil
	}
	s := r.layer
	r.id, r.layer = "", nil
	return s.close()
}

func readJSON(r io.Reader, v any) error {
	raw, err := io.ReadAll(io.LimitReader(r, maxImagesJSON))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// keepNames copies the names a store gives its images aside: a restore gives
// some of them to other images.
func keepNames(images, aside string) error {
	for _, name := range []string{"refs.json", "access.json"} {
		raw, err := os.ReadFile(filepath.Join(images, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := os.MkdirAll(aside, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(aside, name), raw, 0o600); err != nil {
			return err
		}
	}
	return nil
}
