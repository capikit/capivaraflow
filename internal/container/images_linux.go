package container

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"capivaraflow/internal/oci"
)

// OpenImages opens the images under root while no engine runs there (the
// offline restore).
func OpenImages(root string) (*oci.Store, error) {
	ids, _ := detectIDMap()
	if ids.Multi() && ids.helper(helperIDs, "", 0, 10*time.Second) != nil {
		ids = &idMap{uid: ids.uid, gid: ids.gid}
	}
	return openImages(root, ids)
}

func openImages(root string, ids *idMap) (*oci.Store, error) {
	images, err := oci.NewStore(filepath.Join(root, "images"))
	if err != nil || !ids.Multi() {
		return images, err
	}
	// Layers keep their files' owners (unpacked as root of the containers'
	// namespace), and only that namespace can remove them.
	images.Unpack = func(dir string, r io.Reader, lowers []string) error {
		// The helper gets the layer, then the layers below it (for hard
		// links to their files), one absolute path per line.
		dirs := append([]string{dir}, lowers...)
		for _, p := range dirs {
			if !filepath.IsAbs(p) || strings.Contains(p, "\n") {
				return fmt.Errorf("bad layer dir %q", p)
			}
		}
		return ids.helperIn(helperUnpack, strings.Join(dirs, "\n"), 0, time.Hour, r)
	}
	images.RemoveTree = ids.removeTree
	return images, nil
}

// PackLayer writes a layer of a stored image as a layer archive, read inside
// the containers' namespace: its files belong to their users. No image is
// removed meanwhile.
func (n *Native) PackLayer(_ context.Context, id string, w io.Writer) error {
	n.gcMu.Lock()
	defer n.gcMu.Unlock()
	if !n.images.HasLayer(id) {
		return fmt.Errorf("layer %s: %w", id, oci.ErrNotFound)
	}
	return n.ids.helperIO(helperLayer, n.images.LowersOf([]string{id})[0], 0, 12*time.Hour, nil, w)
}
