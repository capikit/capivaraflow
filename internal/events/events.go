// Package events records what the system does to applications, jobs and
// routes, per object, like Kubernetes Events: a type (normal or warning), a
// short reason, a message, and a count with first and last time, because a
// repeated event (a crash loop, a failing check) is merged into one instead
// of piling up.
//
// Recording never blocks the caller and never writes to the database
// directly: events are coalesced in memory and written in one transaction
// every FlushEvery. The store merges an event into an identical one seen
// within MergeWithin, keeps at most KeepPerObject events per object and
// deletes those not seen for TTL. The audit log stays apart: it says who
// changed what; events say what happened next.
package events

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
	"unicode/utf8"

	"capivaraflow/internal/domain"
)

// Tunables; tests shorten them.
var (
	// FlushEvery is how often coalesced events are written.
	FlushEvery = 2 * time.Second
	// MergeWithin is how long after its last occurrence an event still
	// absorbs identical ones (Kubernetes merges within about 10 minutes and
	// keeps events an hour; capivaraflow keeps them longer, so it merges longer).
	MergeWithin = time.Hour
	// KeepPerObject bounds the events of one object.
	KeepPerObject = 100
	// TTL is how long an event is kept after it was last seen.
	TTL = 72 * time.Hour
	// MaxPending bounds the distinct events waiting for a flush; more are
	// dropped (and counted in the log) rather than growing memory.
	MaxPending = 2000
)

// maxMessage is the longest message kept, in bytes.
const maxMessage = 1024

// Store is what the recorder needs from persistence.
type Store interface {
	SaveInfraEvents(ctx context.Context, evs []domain.InfraEvent, mergeWithin time.Duration) error
	InfraEvents(ctx context.Context, q domain.InfraEventQuery) ([]domain.InfraEvent, error)
	CapInfraEvents(ctx context.Context, workspaceID, kind, objectID string, keep int) error
	ExpireInfraEvents(ctx context.Context, before time.Time) (int64, error)
}

// Object is what an event is about.
type Object struct {
	WorkspaceID string
	ProjectID   string
	Kind        string // domain.EventKind*
	ID          string
	Name        string
}

// ForService is the object of an application.
func ForService(s domain.Service) Object {
	return Object{WorkspaceID: s.WorkspaceID, ProjectID: s.ProjectID, Kind: domain.EventKindApplication, ID: s.ID, Name: s.Name}
}

// ForJob is the object of a job.
func ForJob(j domain.Job) Object {
	return Object{WorkspaceID: j.WorkspaceID, ProjectID: j.ProjectID, Kind: domain.EventKindJob, ID: j.ID, Name: j.Name}
}

// ForDomain is the object of the domain a route answers at.
func ForDomain(r domain.Route) Object {
	return Object{WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, Kind: domain.EventKindDomain, ID: r.ID, Name: r.Host}
}

// Recorder coalesces events and writes them in batches. A nil *Recorder
// records nothing, so packages work without one.
type Recorder struct {
	store Store
	log   *slog.Logger
	now   func() time.Time

	mu      sync.Mutex
	pending map[string]*domain.InfraEvent
	order   []string // keys in arrival order, so batches keep it
	dropped int
	flushMu sync.Mutex // one flush at a time
	wake    chan struct{}
}

// New builds a recorder; Start writes what it records.
func New(store Store, log *slog.Logger) *Recorder {
	if log == nil {
		log = slog.Default()
	}
	return &Recorder{store: store, log: log, now: time.Now, pending: map[string]*domain.InfraEvent{}, wake: make(chan struct{}, 1)}
}

// Start flushes every FlushEvery and expires old events every few minutes
// until ctx ends, then flushes what is left.
func (r *Recorder) Start(ctx context.Context) {
	if r == nil {
		return
	}
	go func() {
		t := time.NewTicker(FlushEvery)
		defer t.Stop()
		lastExpire := time.Time{}
		for {
			select {
			case <-ctx.Done():
				fctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = r.Flush(fctx)
				cancel()
				return
			case <-t.C:
			case <-r.wake:
			}
			if err := r.Flush(ctx); err != nil && ctx.Err() == nil {
				r.log.Warn("events: write", "error", err)
			}
			if time.Since(lastExpire) > 10*time.Minute {
				lastExpire = time.Now()
				if _, err := r.store.ExpireInfraEvents(ctx, r.now().Add(-TTL)); err != nil && ctx.Err() == nil {
					r.log.Warn("events: expire", "error", err)
				}
			}
		}
	}()
}

// Normal records a routine event.
func (r *Recorder) Normal(obj Object, reason, format string, args ...any) {
	r.Record(obj, domain.EventNormal, reason, fmt.Sprintf(format, args...))
}

// Warning records an event that needs a look.
func (r *Recorder) Warning(obj Object, reason, format string, args ...any) {
	r.Record(obj, domain.EventWarning, reason, fmt.Sprintf(format, args...))
}

// Record queues an event; an identical one waiting for the flush is merged.
func (r *Recorder) Record(obj Object, typ, reason, message string) {
	if r == nil || obj.ID == "" || obj.WorkspaceID == "" {
		return
	}
	if len(message) > maxMessage {
		cut := maxMessage
		for cut > 0 && !utf8.RuneStart(message[cut]) {
			cut--
		}
		message = message[:cut] + "…"
	}
	t := r.now().UTC()
	ev := domain.InfraEvent{WorkspaceID: obj.WorkspaceID, ProjectID: obj.ProjectID, Kind: obj.Kind, ObjectID: obj.ID,
		ObjectName: obj.Name, Type: typ, Reason: reason, Message: message, Count: 1, FirstSeen: t, LastSeen: t}
	key := ev.Key()
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.pending[key]; p != nil {
		p.Count++
		p.LastSeen = t
		return
	}
	if len(r.pending) >= MaxPending {
		r.dropped++
		return
	}
	r.pending[key] = &ev
	r.order = append(r.order, key)
	if len(r.order) == MaxPending/2 {
		select { // a burst: write it early
		case r.wake <- struct{}{}:
		default:
		}
	}
}

// Flush writes the waiting events now, then trims the objects they touched.
func (r *Recorder) Flush(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.flushMu.Lock()
	defer r.flushMu.Unlock()
	r.mu.Lock()
	batch := make([]domain.InfraEvent, 0, len(r.order))
	for _, k := range r.order {
		batch = append(batch, *r.pending[k])
	}
	dropped := r.dropped
	r.pending, r.order, r.dropped = map[string]*domain.InfraEvent{}, nil, 0
	r.mu.Unlock()
	if dropped > 0 {
		r.log.Warn("events: too many distinct events at once; some were dropped", "dropped", dropped)
	}
	if len(batch) == 0 {
		return nil
	}
	if err := r.store.SaveInfraEvents(ctx, batch, MergeWithin); err != nil {
		return err
	}
	seen := map[[3]string]bool{}
	for _, ev := range batch {
		k := [3]string{ev.WorkspaceID, ev.Kind, ev.ObjectID}
		if seen[k] {
			continue
		}
		seen[k] = true
		if err := r.store.CapInfraEvents(ctx, ev.WorkspaceID, ev.Kind, ev.ObjectID, KeepPerObject); err != nil {
			return err
		}
	}
	return nil
}

// List returns the events matching q, most recently seen first, after
// writing what is waiting so a reader sees everything recorded so far.
func (r *Recorder) List(ctx context.Context, q domain.InfraEventQuery) ([]domain.InfraEvent, error) {
	if r == nil {
		return []domain.InfraEvent{}, nil
	}
	if err := r.Flush(ctx); err != nil {
		r.log.Warn("events: write", "error", err)
	}
	return r.store.InfraEvents(ctx, q)
}
