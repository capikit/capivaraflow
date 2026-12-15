package container

import (
	"context"
	"sort"
	"time"
)

// Image garbage collection, after the kubelet's: when the disk holding the
// images is fuller than a high threshold, images no container uses and
// nothing else references are removed, least recently used first, until it
// is below a low threshold. A manual prune removes every unused image.

// ImagePrune says what an image collection may remove.
type ImagePrune struct {
	// Keep names images something references (applications, jobs, image
	// definitions); they are never removed. Names that are not local are
	// ignored.
	Keep []string
	// All removes every unused image, whatever the disk (a manual prune).
	All bool
	// HighPercent starts a collection when the disk is at least this full;
	// LowPercent is where it stops. HighPercent 0 turns collection off
	// (All still works).
	HighPercent, LowPercent int
	// MinAge spares images used or stored more recently (a pull that a
	// container has not started from yet).
	MinAge time.Duration
}

// RemovedImage is an image a collection removed.
type RemovedImage struct {
	ID       string    `json:"id"`
	Tags     []string  `json:"tags"`
	SizeMB   float64   `json:"sizeMb"`
	LastUsed time.Time `json:"lastUsed"`
}

// PruneResult says what a collection did.
type PruneResult struct {
	Removed []RemovedImage `json:"removed"`
	// FreedMB adds up the sizes of the removed images (layers they shared
	// with kept images stay).
	FreedMB float64 `json:"freedMb"`
	// DiskBefore and DiskAfter are how full the disk was, in percent.
	DiskBefore float64 `json:"diskBefore"`
	DiskAfter  float64 `json:"diskAfter"`
	// Skipped says why nothing was tried ("below the threshold"…).
	Skipped string `json:"skipped,omitempty"`
}

// ImagePruner is implemented by engines whose images capivaraflow collects.
type ImagePruner interface {
	PruneImages(ctx context.Context, p ImagePrune) (PruneResult, error)
	// ImageDisk reports how full the disk holding the images is.
	ImageDisk() (DiskStat, error)
}

// DiskStat is the space of a file system, in bytes.
type DiskStat struct {
	Used  uint64 `json:"used"`
	Avail uint64 `json:"avail"` // what an unprivileged user may still write
}

// UsedPercent is how full the disk is, like df: used over used plus
// available (blocks reserved for root count as neither).
func (d DiskStat) UsedPercent() float64 {
	if d.Used+d.Avail == 0 {
		return 0
	}
	return float64(d.Used) / float64(d.Used+d.Avail) * 100
}

// AboveHigh says whether a collection should start.
func (d DiskStat) AboveHigh(high int) bool {
	return high > 0 && d.UsedPercent() >= float64(high)
}

// BelowLow says whether a collection may stop.
func (d DiskStat) BelowLow(low int) bool {
	return d.UsedPercent() < float64(low)
}

// ImageCandidate is a local image the collector considers.
type ImageCandidate struct {
	ID       string
	Tags     []string
	Size     int64
	LastUsed time.Time
}

// gcOrder returns the images a collection may remove, least recently used
// first: not kept, not in use, and not used within minAge of now.
func gcOrder(images []ImageCandidate, protected func(id string) bool, now time.Time, minAge time.Duration) []ImageCandidate {
	out := make([]ImageCandidate, 0, len(images))
	for _, im := range images {
		if protected(im.ID) {
			continue
		}
		if minAge > 0 && now.Sub(im.LastUsed) < minAge {
			continue
		}
		out = append(out, im)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastUsed.Before(out[j].LastUsed) })
	return out
}

// collect removes images in order while more says the disk needs it. An
// image that fails to go (a container started from it meanwhile) is skipped.
func collect(ordered []ImageCandidate, more func() bool, remove func(ImageCandidate) error) []ImageCandidate {
	var removed []ImageCandidate
	for _, im := range ordered {
		if !more() {
			break
		}
		if remove(im) == nil {
			removed = append(removed, im)
		}
	}
	return removed
}
