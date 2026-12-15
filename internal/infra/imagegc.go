package infra

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"capivaraflow/internal/build"
	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
)

// ImageGC is the automatic image collection policy (the kubelet's image
// garbage collection): above HighPercent of disk use, unused images go,
// least recently used first, until below LowPercent. HighPercent 0 turns
// it off; the manual prune still works.
type ImageGC struct {
	HighPercent int
	LowPercent  int
	Every       time.Duration
}

// imageGCMinAge spares images used or pulled this recently from automatic
// collection: a pull whose container has not started yet.
const imageGCMinAge = 10 * time.Minute

// beforePullEvery bounds the disk checks before pulls.
const beforePullEvery = 30 * time.Second

// ErrNoImageGC means the engine's images are not collected by capivaraflow.
var ErrNoImageGC = fmt.Errorf("removing unused images needs capivaraflow's built-in container engine")

type imageGCState struct {
	mu        sync.Mutex
	lastCheck time.Time
}

// referencedImages lists every image something keeps: the images of
// applications and jobs, the images built from definitions and their base
// images, in every workspace (images are shared by all). It also returns
// the workspaces with infrastructure, which hear about removals.
func (m *Manager) referencedImages(ctx context.Context) ([]string, []string, error) {
	var keep []string
	wss := map[string]bool{}
	svcs, err := m.Store.Services(ctx, "", "")
	if err != nil {
		return nil, nil, err
	}
	for _, s := range svcs {
		keep = append(keep, s.Image)
		wss[s.WorkspaceID] = true
	}
	jobs, err := m.Store.Jobs(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	for _, j := range jobs {
		keep = append(keep, j.Image)
		wss[j.WorkspaceID] = true
	}
	defs, err := m.Store.ImageBuilds(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	for _, b := range defs {
		keep = append(keep, b.Tag())
		if b.ImageID != "" {
			keep = append(keep, b.ImageID)
		}
		keep = append(keep, baseImages(b)...)
		wss[b.WorkspaceID] = true
	}
	list := make([]string, 0, len(wss))
	for ws := range wss {
		list = append(list, ws)
	}
	return keep, list, nil
}

// baseImages are the FROM images of a definition (kept so a rebuild does
// not download them again).
func baseImages(b domain.ImageBuild) []string {
	var plan build.Plan
	var err error
	if b.Recipe != "" {
		plan, _, err = build.ParseRecipe([]byte(b.Recipe))
	} else {
		plan, err = build.ParseDockerfile([]byte(b.Dockerfile))
	}
	if err != nil {
		return nil
	}
	var out []string
	for _, st := range plan.Stages {
		if st.From != "" && !strings.Contains(st.From, "$") {
			out = append(out, st.From)
		}
	}
	return out
}

// PruneImages removes unused images: every one when all (the manual
// action), else the automatic collection by the policy. It records an
// event per removed image in each workspace with infrastructure, and an
// audit entry when the system did it on its own.
func (m *Manager) PruneImages(ctx context.Context, all bool) (container.PruneResult, error) {
	pr, ok := m.Engine.(container.ImagePruner)
	if !ok || m.Engine == nil {
		return container.PruneResult{}, ErrNoImageGC
	}
	if !all && m.buildsRunning() {
		return container.PruneResult{Removed: []container.RemovedImage{}, Skipped: "an image is being built"}, nil
	}
	keep, wss, err := m.referencedImages(ctx)
	if err != nil {
		return container.PruneResult{}, err
	}
	p := container.ImagePrune{Keep: keep, All: all, HighPercent: m.ImageGC.HighPercent, LowPercent: m.ImageGC.LowPercent}
	if !all {
		p.MinAge = imageGCMinAge
	}
	res, err := pr.PruneImages(ctx, p)
	if err != nil {
		return res, err
	}
	for _, im := range res.Removed {
		name := imageName(im)
		for _, ws := range wss {
			m.Recorder.Normal(events.Object{WorkspaceID: ws, Kind: domain.EventKindImage, ID: im.ID, Name: name},
				domain.ReasonImageRemoved, "removed unused image %s (%.0f MB, last used %s)", name, im.SizeMB, im.LastUsed.Format(time.RFC3339))
			if !all {
				_ = m.Store.Audit(ctx, domain.AuditEvent{WorkspaceID: ws, Actor: domain.ActorSystem, Action: "image.gc",
					Target: im.ID, TargetName: name, Details: map[string]any{"sizeMb": im.SizeMB, "diskBefore": res.DiskBefore}})
			}
		}
	}
	return res, nil
}

func imageName(im container.RemovedImage) string {
	if len(im.Tags) > 0 {
		return strings.Join(im.Tags, ", ")
	}
	return strings.TrimPrefix(im.ID, "sha256:")[:12]
}

func (m *Manager) buildsRunning() bool {
	m.builds.init()
	m.builds.mu.Lock()
	defer m.builds.mu.Unlock()
	return len(m.builds.running) > 0
}

// collectIfFull runs the automatic collection when the disk is above the
// high threshold.
func (m *Manager) collectIfFull(ctx context.Context, log *slog.Logger) {
	pr, ok := m.Engine.(container.ImagePruner)
	if !ok || m.ImageGC.HighPercent <= 0 {
		return
	}
	if d, err := pr.ImageDisk(); err != nil || !d.AboveHigh(m.ImageGC.HighPercent) {
		return
	}
	res, err := m.PruneImages(ctx, false)
	switch {
	case err != nil:
		log.Warn("image collection", "error", err)
	case len(res.Removed) > 0:
		log.Info("removed unused images", "count", len(res.Removed), "freedMb", int(res.FreedMB),
			"diskBefore", fmt.Sprintf("%.0f%%", res.DiskBefore), "diskAfter", fmt.Sprintf("%.0f%%", res.DiskAfter))
	case res.Skipped == "":
		log.Warn("the disk holding images is full and no unused image is left to remove",
			"disk", fmt.Sprintf("%.0f%%", res.DiskAfter), "high", m.ImageGC.HighPercent)
	}
}

// BeforePull frees disk before a download, at most every beforePullEvery.
func (m *Manager) BeforePull(log *slog.Logger) func(ctx context.Context) {
	return func(ctx context.Context) {
		m.imageGC.mu.Lock()
		if time.Since(m.imageGC.lastCheck) < beforePullEvery {
			m.imageGC.mu.Unlock()
			return
		}
		m.imageGC.lastCheck = time.Now()
		m.imageGC.mu.Unlock()
		m.collectIfFull(ctx, log)
	}
}

// StartImageGC checks the disk every ImageGC.Every until ctx ends.
func (m *Manager) StartImageGC(ctx context.Context, log *slog.Logger) {
	if _, ok := m.Engine.(container.ImagePruner); !ok || m.ImageGC.HighPercent <= 0 {
		return
	}
	every := m.ImageGC.Every
	if every <= 0 {
		every = 5 * time.Minute
	}
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				m.collectIfFull(ctx, log)
			}
		}
	}()
}
