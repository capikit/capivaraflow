package supply

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
)

// ImageBuilder builds an image definition into local/<name>.
type ImageBuilder interface {
	BuildImage(ctx context.Context, b domain.ImageBuild, noCache bool, log func(string)) (BuildOutcome, error)
}

// BuildOutcome is a finished build.
type BuildOutcome struct {
	ImageID string
	Steps   int
	Cached  int
}

const (
	buildTimeout = 2 * time.Hour
	logKeep      = 64 << 10
)

// builds tracks builds in progress: their live log and how to stop them.
type builds struct {
	mu      sync.Mutex
	running map[string]*liveBuild // by image name
	slot    chan struct{}         // one build at a time: builds use a lot of memory
}

type liveBuild struct {
	mu      sync.Mutex
	log     []byte
	cancel  context.CancelFunc
	stopped atomic.Bool // by somebody, not by the time limit
}

func (l *liveBuild) write(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.log = append(l.log, line...)
	l.log = append(l.log, '\n')
	if len(l.log) > 2*logKeep {
		l.log = append([]byte(nil), l.log[len(l.log)-logKeep:]...)
	}
}

func (l *liveBuild) tail() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.log) > logKeep {
		return string(l.log[len(l.log)-logKeep:])
	}
	return string(l.log)
}

func (b *builds) init() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.running == nil {
		b.running = map[string]*liveBuild{}
		b.slot = make(chan struct{}, 1)
	}
}

// SaveImage creates or replaces an image definition and builds it when the
// definition is new or changed.
func (d *Desk) SaveImage(ctx context.Context, b domain.ImageBuild) (domain.ImageBuild, error) {
	cur, err := d.store.ImageBuild(ctx, b.WorkspaceID, b.Name)
	exists := err == nil
	if exists {
		b.CreatedBy = cur.CreatedBy
		b.Status, b.ImageID, b.StartedAt, b.BuiltAt, b.BuiltHash, b.Error, b.Log, b.Cached, b.Steps =
			cur.Status, cur.ImageID, cur.StartedAt, cur.BuiltAt, cur.BuiltHash, cur.Error, cur.Log, cur.Cached, cur.Steps
	}
	pid, err := d.records.PlaceNew(ctx, b.WorkspaceID, b.ProjectID, exists)
	if err != nil {
		return b, err
	}
	b.ID, b.ProjectID = "", pid
	saved, err := d.store.SaveImageBuild(ctx, b)
	if err != nil {
		return saved, err
	}
	// A definition that reads its Dockerfile from a volume is built when the
	// files are there: by the Build image step or by hand.
	if d.builder != nil && !saved.FromContext() && saved.BuiltHash != saved.DefinitionHash() && !d.isBuilding(saved.Name) {
		return d.StartBuild(ctx, saved.WorkspaceID, saved.Name, false)
	}
	return saved, nil
}

// Images lists a workspace's image definitions, with the live log of
// those being built.
func (d *Desk) Images(ctx context.Context, ws string) ([]domain.ImageBuild, error) {
	list, err := d.store.ImageBuilds(ctx, ws)
	if err != nil {
		return nil, err
	}
	for i := range list {
		d.withLive(&list[i])
	}
	return list, nil
}

// Image finds one image definition by name or id.
func (d *Desk) Image(ctx context.Context, ws, name string) (domain.ImageBuild, error) {
	b, err := d.store.ImageBuild(ctx, ws, name)
	if err != nil {
		return b, err
	}
	d.withLive(&b)
	return b, nil
}

func (d *Desk) withLive(b *domain.ImageBuild) {
	d.state.builds.init()
	d.state.builds.mu.Lock()
	l := d.state.builds.running[b.Name]
	d.state.builds.mu.Unlock()
	if l != nil {
		b.Status, b.Log = "building", l.tail()
	}
}

func (d *Desk) isBuilding(name string) bool {
	d.state.builds.init()
	d.state.builds.mu.Lock()
	defer d.state.builds.mu.Unlock()
	return d.state.builds.running[name] != nil
}

// StartBuild builds an image in the background. noCache runs every step.
func (d *Desk) StartBuild(ctx context.Context, ws, name string, noCache bool) (domain.ImageBuild, error) {
	if d.builder == nil {
		return domain.ImageBuild{}, desk.ErrUnavailable
	}
	b, err := d.store.ImageBuild(ctx, ws, name)
	if err != nil {
		return b, err
	}
	d.state.builds.init()
	d.state.builds.mu.Lock()
	if d.state.builds.running[b.Name] != nil {
		d.state.builds.mu.Unlock()
		return b, fmt.Errorf("%s is already being built", b.Name)
	}
	bctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	live := &liveBuild{cancel: cancel}
	d.state.builds.running[b.Name] = live
	d.state.builds.mu.Unlock()

	now := time.Now().UTC()
	b.Status, b.StartedAt, b.Error, b.Log = "building", &now, "", ""
	if b, err = d.store.SaveImageBuild(ctx, b); err != nil {
		d.finishLive(b.Name)
		cancel()
		return b, err
	}
	go func() {
		d.runBuild(bctx, cancel, live, b, noCache)
		if !live.stopped.Load() {
			d.buildChanged(b)
		}
	}()
	return b, nil
}

// buildChanged builds an image again when its definition changed while it
// was being built: saving it then started no build of its own.
func (d *Desk) buildChanged(was domain.ImageBuild) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cur, err := d.store.ImageBuild(ctx, was.WorkspaceID, was.Name)
	if err != nil || cur.FromContext() || cur.DefinitionHash() == was.DefinitionHash() {
		return
	}
	_, _ = d.StartBuild(ctx, cur.WorkspaceID, cur.Name, false)
}

func (d *Desk) runBuild(ctx context.Context, cancel context.CancelFunc, live *liveBuild, b domain.ImageBuild, noCache bool) {
	defer cancel()
	defer d.finishLive(b.Name)
	select {
	case d.state.builds.slot <- struct{}{}:
	default:
		live.write("waiting for another build to finish…")
		select {
		case d.state.builds.slot <- struct{}{}:
		case <-ctx.Done():
			d.saveOutcome(b, BuildOutcome{}, live, ctx.Err())
			return
		}
	}
	defer func() { <-d.state.builds.slot }()
	out, err := d.builder.BuildImage(ctx, b, noCache, live.write)
	if err != nil {
		live.write("error: " + err.Error())
	}
	d.saveOutcome(b, out, live, err)
}

func (d *Desk) saveOutcome(b domain.ImageBuild, out BuildOutcome, live *liveBuild, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The definition may have changed meanwhile; keep it, record the outcome.
	if cur, e := d.store.ImageBuild(ctx, b.WorkspaceID, b.Name); e == nil {
		cur.Log = live.tail()
		now := time.Now().UTC()
		if err != nil {
			cur.Status, cur.Error = "failed", errMessage(err)
		} else {
			cur.Status, cur.Error, cur.ImageID, cur.BuiltAt = "ready", "", out.ImageID, &now
			cur.BuiltHash, cur.Steps, cur.Cached = b.DefinitionHash(), out.Steps, out.Cached
		}
		_, _ = d.store.SaveImageBuild(ctx, cur)
	}
}

func errMessage(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "the build took longer than " + buildTimeout.String()
	case errors.Is(err, context.Canceled):
		return "the build was stopped"
	}
	msg := err.Error()
	if len(msg) > 2000 {
		msg = msg[:2000] + "…"
	}
	return msg
}

func (d *Desk) finishLive(name string) {
	d.state.builds.mu.Lock()
	delete(d.state.builds.running, name)
	d.state.builds.mu.Unlock()
}

// StopBuild stops a build in progress.
func (d *Desk) StopBuild(ctx context.Context, ws, name string) error {
	b, err := d.store.ImageBuild(ctx, ws, name)
	if err != nil {
		return err
	}
	d.state.builds.init()
	d.state.builds.mu.Lock()
	l := d.state.builds.running[b.Name]
	d.state.builds.mu.Unlock()
	if l == nil {
		return fmt.Errorf("%s is not being built", b.Name)
	}
	l.stopped.Store(true)
	l.cancel()
	return nil
}

// DeleteImage removes an image definition (stopping its build). The image
// itself stays in the image list until removed there.
func (d *Desk) DeleteImage(ctx context.Context, ws, name string) error {
	b, err := d.store.ImageBuild(ctx, ws, name)
	if err != nil {
		return err
	}
	_ = d.StopBuild(ctx, ws, name)
	return d.store.DeleteImageBuild(ctx, ws, b.ID)
}
