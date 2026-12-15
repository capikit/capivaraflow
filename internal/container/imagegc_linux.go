package container

import (
	"context"
	"errors"
	"syscall"
	"time"
)

// ImageDisk reports how full the file system holding the containers and
// images is.
func (n *Native) ImageDisk() (DiskStat, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(n.root, &st); err != nil {
		return DiskStat{}, err
	}
	bs := uint64(st.Bsize)
	return DiskStat{Used: (st.Blocks - st.Bfree) * bs, Avail: st.Bavail * bs}, nil
}

var errProtected = errors.New("image is in use")

// PruneImages removes images no container uses and p.Keep does not name:
// every one with p.All, else the least recently used while the disk is
// above p.HighPercent, until it is below p.LowPercent.
func (n *Native) PruneImages(ctx context.Context, p ImagePrune) (PruneResult, error) {
	n.gcMu.Lock()
	defer n.gcMu.Unlock()
	res := PruneResult{Removed: []RemovedImage{}}
	disk, err := n.ImageDisk()
	if err != nil {
		return res, err
	}
	res.DiskBefore, res.DiskAfter = disk.UsedPercent(), disk.UsedPercent()
	if !p.All && !disk.AboveHigh(p.HighPercent) {
		res.Skipped = "the disk is below the threshold"
		return res, nil
	}
	list, err := n.images.List()
	if err != nil {
		return res, err
	}
	keep := map[string]bool{}
	for _, name := range p.Keep {
		if img, err := n.images.Get(name); err == nil {
			keep[img.ID] = true
		}
	}
	protected := func(id string) bool { return keep[id] || n.ImageInUse(id) }
	cands := make([]ImageCandidate, 0, len(list))
	for _, img := range list {
		cands = append(cands, ImageCandidate{ID: img.ID, Tags: img.Refs, Size: n.images.DiskSize(img), LastUsed: img.LastUsed})
	}
	more := func() bool {
		if ctx.Err() != nil {
			return false
		}
		if p.All {
			return true
		}
		d, err := n.ImageDisk()
		return err == nil && !d.BelowLow(p.LowPercent)
	}
	removed := collect(gcOrder(cands, protected, time.Now(), p.MinAge), more, func(im ImageCandidate) error {
		if protected(im.ID) { // a container started from it meanwhile
			return errProtected
		}
		_, err := n.images.Remove("sha256:"+im.ID, n.ImageInUse)
		if err != nil && n.log != nil {
			n.log.Warn("image collection", "image", im.ID[:12], "error", err)
		}
		return err
	})
	for _, im := range removed {
		mb := float64(im.Size) / (1 << 20)
		res.Removed = append(res.Removed, RemovedImage{ID: "sha256:" + im.ID, Tags: im.Tags, SizeMB: mb, LastUsed: im.LastUsed})
		res.FreedMB += mb
	}
	if d, err := n.ImageDisk(); err == nil {
		res.DiskAfter = d.UsedPercent()
	}
	return res, nil
}
