package infra

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"capivaraflow/internal/domain"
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
	mu     sync.Mutex
	log    []byte
	cancel context.CancelFunc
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
func (m *Manager) SaveImage(ctx context.Context, b domain.ImageBuild) (domain.ImageBuild, error) {
	cur, err := m.Store.ImageBuild(ctx, b.WorkspaceID, b.Name)
	exists := err == nil
	if exists {
		b.CreatedBy = cur.CreatedBy
		b.Status, b.ImageID, b.BuiltAt, b.BuiltHash, b.Error, b.Log, b.Cached, b.Steps =
			cur.Status, cur.ImageID, cur.BuiltAt, cur.BuiltHash, cur.Error, cur.Log, cur.Cached, cur.Steps
	}
	pid, err := m.placeNew(ctx, b.WorkspaceID, b.ProjectID, exists)
	if err != nil {
		return b, err
	}
	b.ID, b.ProjectID = "", pid
	saved, err := m.Store.SaveImageBuild(ctx, b)
	if err != nil {
		return saved, err
	}
	// A definition that reads its Dockerfile from a volume is built when the
	// files are there: by the Build image step or by hand.
	if m.Builder != nil && !saved.FromContext() && saved.BuiltHash != saved.DefinitionHash() && !m.isBuilding(saved.Name) {
		return m.StartBuild(ctx, saved.WorkspaceID, saved.Name, false)
	}
	return saved, nil
}

// Images lists a workspace's image definitions, with the live log of
// those being built.
func (m *Manager) Images(ctx context.Context, ws string) ([]domain.ImageBuild, error) {
	list, err := m.Store.ImageBuilds(ctx, ws)
	if err != nil {
		return nil, err
	}
	for i := range list {
		m.withLive(&list[i])
	}
	return list, nil
}

// Image finds one image definition by name or id.
func (m *Manager) Image(ctx context.Context, ws, name string) (domain.ImageBuild, error) {
	b, err := m.Store.ImageBuild(ctx, ws, name)
	if err != nil {
		return b, err
	}
	m.withLive(&b)
	return b, nil
}

func (m *Manager) withLive(b *domain.ImageBuild) {
	m.builds.init()
	m.builds.mu.Lock()
	l := m.builds.running[b.Name]
	m.builds.mu.Unlock()
	if l != nil {
		b.Status, b.Log = "building", l.tail()
	}
}

func (m *Manager) isBuilding(name string) bool {
	m.builds.init()
	m.builds.mu.Lock()
	defer m.builds.mu.Unlock()
	return m.builds.running[name] != nil
}

// StartBuild builds an image in the background. noCache runs every step.
func (m *Manager) StartBuild(ctx context.Context, ws, name string, noCache bool) (domain.ImageBuild, error) {
	if m.Builder == nil {
		return domain.ImageBuild{}, ErrUnavailable
	}
	b, err := m.Store.ImageBuild(ctx, ws, name)
	if err != nil {
		return b, err
	}
	m.builds.init()
	m.builds.mu.Lock()
	if m.builds.running[b.Name] != nil {
		m.builds.mu.Unlock()
		return b, fmt.Errorf("%s is already being built", b.Name)
	}
	bctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	live := &liveBuild{cancel: cancel}
	m.builds.running[b.Name] = live
	m.builds.mu.Unlock()

	b.Status, b.Error, b.Log = "building", "", ""
	if b, err = m.Store.SaveImageBuild(ctx, b); err != nil {
		m.finishLive(b.Name)
		cancel()
		return b, err
	}
	go m.runBuild(bctx, cancel, live, b, noCache)
	return b, nil
}

func (m *Manager) runBuild(ctx context.Context, cancel context.CancelFunc, live *liveBuild, b domain.ImageBuild, noCache bool) {
	defer cancel()
	defer m.finishLive(b.Name)
	select {
	case m.builds.slot <- struct{}{}:
	default:
		live.write("waiting for another build to finish…")
		select {
		case m.builds.slot <- struct{}{}:
		case <-ctx.Done():
			m.saveOutcome(b, BuildOutcome{}, live, ctx.Err())
			return
		}
	}
	defer func() { <-m.builds.slot }()
	out, err := m.Builder.BuildImage(ctx, b, noCache, live.write)
	if err != nil {
		live.write("error: " + err.Error())
	}
	m.saveOutcome(b, out, live, err)
}

func (m *Manager) saveOutcome(b domain.ImageBuild, out BuildOutcome, live *liveBuild, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The definition may have changed meanwhile; keep it, record the outcome.
	if cur, e := m.Store.ImageBuild(ctx, b.WorkspaceID, b.Name); e == nil {
		cur.Log = live.tail()
		now := time.Now().UTC()
		if err != nil {
			cur.Status, cur.Error = "failed", errMessage(err)
		} else {
			cur.Status, cur.Error, cur.ImageID, cur.BuiltAt = "ready", "", out.ImageID, &now
			cur.BuiltHash, cur.Steps, cur.Cached = b.DefinitionHash(), out.Steps, out.Cached
		}
		_, _ = m.Store.SaveImageBuild(ctx, cur)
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

func (m *Manager) finishLive(name string) {
	m.builds.mu.Lock()
	delete(m.builds.running, name)
	m.builds.mu.Unlock()
}

// StopBuild stops a build in progress.
func (m *Manager) StopBuild(ctx context.Context, ws, name string) error {
	b, err := m.Store.ImageBuild(ctx, ws, name)
	if err != nil {
		return err
	}
	m.builds.init()
	m.builds.mu.Lock()
	l := m.builds.running[b.Name]
	m.builds.mu.Unlock()
	if l == nil {
		return fmt.Errorf("%s is not being built", b.Name)
	}
	l.cancel()
	return nil
}

// DeleteImage removes an image definition (stopping its build). The image
// itself stays in the image list until removed there.
func (m *Manager) DeleteImage(ctx context.Context, ws, name string) error {
	b, err := m.Store.ImageBuild(ctx, ws, name)
	if err != nil {
		return err
	}
	_ = m.StopBuild(ctx, ws, name)
	return m.Store.DeleteImageBuild(ctx, ws, b.ID)
}
