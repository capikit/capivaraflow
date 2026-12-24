package container

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"
)

// volumeCheckEvery is how often the volumes with a size limit are measured
// while something may write to them.
var volumeCheckEvery = 5 * time.Second

// writes lists the named volumes a container may write to. A container that
// was made has the folders of its volumes in place of their names.
func (n *Native) writes(s Spec) []string {
	volumes := filepath.Join(n.root, "volumes")
	set := map[string]bool{}
	add := func(ms []Mount) {
		for _, m := range ms {
			switch {
			case m.ReadOnly:
			case !filepath.IsAbs(m.Source):
				set[m.Source] = true
			case filepath.Dir(m.Source) == volumes:
				set[filepath.Base(m.Source)] = true
			}
		}
	}
	add(s.Mounts)
	for _, h := range s.Helpers {
		add(h.Mounts)
	}
	return slices.Sorted(maps.Keys(set))
}

// KeepVolumeLimits stops the containers that write to a volume over its
// limit, and lets none start until it fits again, until ctx ends. A plain
// folder has no limit of its own that an unprivileged server could set, so
// the volume may go over for the seconds between two checks.
func (n *Native) KeepVolumeLimits(ctx context.Context, limits func(context.Context) (map[string]VolumeLimit, error)) {
	n.volumeLimits.Store(&limits)
	every := volumeCheckEvery
	go func() {
		wait := every
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			start := time.Now()
			n.checkVolumes(ctx)
			// Large volumes take a while to add up: rest longer than that.
			wait = max(every, 5*time.Since(start))
		}
	}()
}

func (n *Native) checkVolumes(ctx context.Context) {
	limits, err := (*n.volumeLimits.Load())(ctx)
	if err != nil {
		n.log.Warn("volume limits", "error", err)
		return
	}
	if len(limits) == 0 {
		return
	}
	type writer struct {
		c    *native
		vols []string
	}
	var running []writer
	n.mu.Lock()
	for _, c := range n.ctrs {
		if c.Pid != 0 {
			running = append(running, writer{c, n.writes(c.Spec)})
		}
	}
	n.mu.Unlock()
	over := map[string]error{} // each measured once
	for _, w := range running {
		for _, v := range w.vols {
			l, ok := limits[v]
			if !ok {
				continue
			}
			full, seen := over[v]
			if !seen {
				full = n.overLimit(ctx, v, l)
				over[v] = full
			}
			if full == nil {
				continue
			}
			if _, busy := n.stopping.LoadOrStore(w.c.ID, true); busy {
				break
			}
			n.log.Warn("stopping a container: its volume is full", "container", w.c.Name, "volume", l.Name, "limitMb", l.SizeMB)
			go func(c *native, spec Spec) {
				defer n.stopping.Delete(c.ID)
				_ = n.kill(c, stopTimeout(-1, spec))
			}(w.c, w.c.Spec)
			break
		}
	}
}

func (n *Native) overLimit(ctx context.Context, volume string, l VolumeLimit) error {
	mb := float64(n.volumeBytes(ctx, filepath.Join(n.root, "volumes", volume))) / (1 << 20)
	if l.SizeMB <= 0 || mb <= float64(l.SizeMB) {
		return nil
	}
	return fmt.Errorf("%w: %s holds %.0f MB of %d MB; delete files or give it more room (sizeMb)", ErrVolumeFull, l.Name, mb, l.SizeMB)
}

// VolumesFull says which volume a container with these settings writes to is
// over its limit (ErrVolumeFull), or nil.
func (n *Native) VolumesFull(ctx context.Context, s Spec) error {
	f := n.volumeLimits.Load()
	vols := n.writes(s)
	if f == nil || len(vols) == 0 {
		return nil
	}
	limits, err := (*f)(ctx)
	if err != nil {
		return nil // what cannot be known does not stop an application
	}
	for _, v := range vols {
		if l, ok := limits[v]; ok {
			if err := n.overLimit(ctx, v, l); err != nil {
				return err
			}
		}
	}
	return nil
}
