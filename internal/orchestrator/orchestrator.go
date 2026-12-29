// Package orchestrator keeps services in their desired state on capivaraflow's
// container engine, like a small Kubernetes control loop: it starts missing
// replicas, restarts failed ones with backoff, replaces outdated ones one at a
// time, removes what is no longer wanted, and listens on each service port,
// spreading connections over the ready replicas.
package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"slices"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/events"
	"capivaraflow/internal/imagepull"
	"capivaraflow/internal/runconfig"
)

// LabelService marks a service's containers.
const LabelService = "io.capivaraflow.service"

// MinReady is how long a replica must keep running before it counts as
// ready, so one that crashes right after starting is never reported ready.
var MinReady = 5 * time.Second

// StableAfter is how long after its last restart a service must be healthy
// before the restart backoff starts over, so a replica that passes its
// readiness check but keeps failing its liveness check still backs off.
var StableAfter = time.Minute

// Store is what the orchestrator needs from persistence.
type Store interface {
	Services(ctx context.Context, workspaceID, projectID string) ([]domain.Service, error)
	Service(ctx context.Context, workspaceID, idOrName string) (domain.Service, error)
	SaveService(ctx context.Context, svc domain.Service) (domain.Service, bool, error)
	DeleteService(ctx context.Context, workspaceID, id string) error
	Audit(ctx context.Context, ev domain.AuditEvent) error
}

// Orchestrator reconciles services.
type Orchestrator struct {
	store Store
	eng   container.Engine
	log   *slog.Logger
	every time.Duration

	kick chan struct{}
	mu   sync.Mutex
	svcs map[string]*state // by service id
	// started is when this orchestrator was made: what was stored before
	// it and has no container was asleep or stopped (sleep.go).
	started time.Time
	// limits are the memory and CPU limits set on running containers since
	// they were made (their label says what they were made with).
	limits map[string]string

	// config reads the connections applications take values from.
	config *runconfig.Resolver

	// events records what the loop does (nil records nothing).
	events *events.Recorder

	// aliases gives more names a new replica is found by in its network: the
	// services that choose its workload by label (nil gives none).
	aliases func(domain.Service) []string
	// leaving is told that copies of a workspace are about to stop, so that
	// nobody goes on with connections kept to them (nil tells nobody).
	leaving func(workspaceID string)
	// stopped is closed when the control loop ends.
	stopped chan struct{}
}

// UseConfig lets applications take variables and files from connections.
func (o *Orchestrator) UseConfig(r *runconfig.Resolver) { o.config = r }

// UseAliases sets the names, beyond its own, a service's new replicas are
// found by in their network. Call it before Run.
func (o *Orchestrator) UseAliases(f func(domain.Service) []string) { o.aliases = f }

// UseLeaving sets who is told that copies of a workspace are about to stop:
// whoever keeps connections to them lets those go. Call it before Run.
func (o *Orchestrator) UseLeaving(f func(workspaceID string)) { o.leaving = f }

// state is what the orchestrator remembers about a service between passes.
type state struct {
	svc       domain.Service
	restarts  int
	failures  int       // consecutive, for backoff
	nextTry   time.Time // backoff deadline
	lastError string
	ports     map[int]*listener
	replicas  []domain.ServiceReplica
	rr        atomic.Uint64
	conns     map[string]int  // connections handed out, by container id
	leaving   map[string]bool // copies about to stop, by container id: nobody new reaches them

	probes         map[string]*probeState // by container id
	killed         map[string]string      // replicas stopped by a failed check, and why
	healthRestarts int
	lastRestart    time.Time

	ev      eventState    // for the event history; only the control loop uses it
	sleep   sleepState    // sleeping when idle (sleep.go)
	rollout rollout       // the current revision's (rollout.go)
	words   lastWords     // of the last revision given up on (rollout.go)
	image   revisionImage // the current revision's (image.go); only the control loop uses it
}

type listener struct {
	l      net.Listener
	target int
	public bool
	addr   string
	err    string
}

// New builds an orchestrator; Start runs it.
func New(store Store, eng container.Engine, log *slog.Logger) *Orchestrator {
	return &Orchestrator{store: store, eng: eng, log: log, every: 5 * time.Second, kick: make(chan struct{}, 1), svcs: map[string]*state{}, started: time.Now(), stopped: make(chan struct{})}
}

// Stopped is closed when the control loop has ended (after Start's ctx did).
func (o *Orchestrator) Stopped() <-chan struct{} { return o.stopped }

// Start runs the control loop until ctx ends.
func (o *Orchestrator) Start(ctx context.Context) {
	go func() {
		defer close(o.stopped)
		t := time.NewTicker(o.every)
		defer t.Stop()
		for {
			o.reconcile(ctx)
			select {
			case <-ctx.Done():
				o.closeAll()
				return
			case <-t.C:
			case <-o.kick:
			}
		}
	}()
}

// Kick asks for a reconcile pass now.
func (o *Orchestrator) Kick() {
	select {
	case o.kick <- struct{}{}:
	default:
	}
}

func (o *Orchestrator) reconcile(ctx context.Context) {
	svcs, err := o.store.Services(ctx, "", "")
	if err != nil {
		o.log.Warn("orchestrator: list services", "error", err)
		return
	}
	ctrs, err := o.eng.List(ctx, map[string]string{container.LabelManaged: "true"}, true)
	if err != nil {
		o.log.Warn("orchestrator: list containers", "error", err)
		return
	}
	bySvc := map[string][]container.Info{}
	exists := map[string]bool{}
	for _, c := range ctrs {
		exists[c.ID] = true
		if id := c.Labels[LabelService]; id != "" {
			bySvc[id] = append(bySvc[id], c)
		}
	}
	o.mu.Lock()
	for id := range o.limits {
		if !exists[id] {
			delete(o.limits, id)
		}
	}
	o.mu.Unlock()
	wanted := map[string]bool{}
	for _, svc := range svcs {
		wanted[svc.ID] = true
		st := o.stateOf(svc)
		err := o.reconcileOne(ctx, st, bySvc[svc.ID])
		if err != nil {
			o.mu.Lock()
			st.lastError = err.Error()
			st.failures++
			st.nextTry = time.Now().Add(backoff(st.failures))
			o.mu.Unlock()
			o.log.Warn("orchestrator", "service", svc.Name, "error", err)
			o.noteError(st, err)
		}
		o.checkRollout(ctx, st, err == nil) // rollout.go
	}
	// Containers of deleted services go away, and so do their ports.
	for id, list := range bySvc {
		if wanted[id] {
			continue
		}
		ids := make([]string, 0, len(list))
		for _, c := range list {
			ids = append(ids, c.ID)
		}
		_ = o.retire(ctx, ids...)
	}
	o.mu.Lock()
	for id, st := range o.svcs {
		if !wanted[id] {
			for _, l := range st.ports {
				if l.l != nil {
					l.l.Close()
				}
			}
			for _, ps := range st.probes {
				ps.cancel()
			}
			delete(o.svcs, id)
		}
	}
	o.mu.Unlock()
}

func (o *Orchestrator) stateOf(svc domain.Service) *state {
	o.mu.Lock()
	defer o.mu.Unlock()
	st, ok := o.svcs[svc.ID]
	if !ok {
		st = &state{ports: map[int]*listener{}, probes: map[string]*probeState{}, killed: map[string]string{}, conns: map[string]int{}, leaving: map[string]bool{}}
		o.svcs[svc.ID] = st
	}
	if st.svc.SpecHash() != svc.SpecHash() {
		st.failures, st.nextTry = 0, time.Time{} // a new spec deserves a fresh try
		for i := range st.replicas {
			st.replicas[i].Current = false // seen running what was asked before
		}
		if ok && st.sleep.asleep {
			// An update wakes a sleeping one: its rollout needs copies to
			// prove the new definition (asleep, it would fail and be undone).
			st.sleep.asleep, st.sleep.lastUsed = false, time.Now()
		}
	}
	st.svc = svc
	return st
}

// volumeFullWait is how often a replica stopped for a full volume tries again.
var volumeFullWait = 5 * time.Second

func backoff(failures int) time.Duration {
	d := time.Duration(1<<min(failures, 6)) * time.Second // 2s … 64s
	if d > time.Minute {
		d = time.Minute
	}
	return d
}

// retire ends replicas the way Kubernetes ends a pod: the stop signal
// (the application's, else the image's STOPSIGNAL, else SIGTERM), the
// container's grace period (the application's stopTimeoutSec, else
// container.DefaultStopTimeout), a kill if it is still running, then
// removal. Replicas retire together, so the wait is one grace period.
func (o *Orchestrator) retire(ctx context.Context, ids ...string) error {
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = o.eng.Stop(ctx, id, -1) // Remove kills it if this failed
			errs[i] = o.eng.Remove(ctx, id, true)
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// drainWait is how long the connections a copy has may go on before it is told
// to stop. What still goes on then has the copy's own grace period.
var drainWait = 5 * time.Second

// handOver makes the other copies answer from now on for those that are about
// to stop, ready being the ones known to answer, and lets what goes on with
// them end. Without another copy to answer there is nothing to wait for.
func (o *Orchestrator) handOver(ctx context.Context, st *state, ready, ids []string) {
	o.mu.Lock()
	for _, id := range ids {
		st.leaving[id] = true
	}
	others := false
	for i := range st.replicas {
		r := &st.replicas[i]
		// This pass found it ready; the list is of the one before.
		r.Ready = r.Ready || slices.Contains(ready, r.ID)
		others = others || (r.Ready && !st.leaving[r.ID])
	}
	ws := st.svc.WorkspaceID
	o.mu.Unlock()
	if o.leaving != nil {
		o.leaving(ws)
	}
	for end := time.Now().Add(drainWait); others && time.Now().Before(end); {
		o.mu.Lock()
		going := 0
		for _, id := range ids {
			going += st.conns[id]
		}
		o.mu.Unlock()
		if going == 0 || !sleep(ctx, 20*time.Millisecond) {
			return
		}
	}
}

// letGo ends copies others take over from (handOver, then retire).
func (o *Orchestrator) letGo(ctx context.Context, st *state, ready, ids []string) error {
	o.handOver(ctx, st, ready, ids)
	err := o.retire(ctx, ids...)
	if err != nil {
		// Still there, and maybe still at work: it is reached until the next try.
		o.mu.Lock()
		for _, id := range ids {
			delete(st.leaving, id)
		}
		o.mu.Unlock()
	}
	return err
}

// reconcileOne moves one service toward its desired state.
func (o *Orchestrator) reconcileOne(ctx context.Context, st *state, ctrs []container.Info) error {
	svc := st.svc
	// The hash covers the versions of the connections the application
	// reads, so editing one rolls it (values never enter the hash).
	digest, err := o.config.Digest(ctx, svc.WorkspaceID, runconfig.Of(svc))
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	hash := domain.WithConfig(svc.SpecHash(), digest)
	desired := svc.Replicas
	if asleep := o.sleeps(st, time.Now(), len(ctrs)); svc.Stopped || asleep {
		desired = 0
	}
	sort.Slice(ctrs, func(i, j int) bool { return ctrs[i].CreatedAt.Before(ctrs[j].CreatedAt) })
	var current, outdated []container.Info
	for _, c := range ctrs {
		if c.Labels[container.LabelSpec] == hash {
			current = append(current, c)
		} else {
			outdated = append(outdated, c)
		}
	}
	o.noteDesired(st, desired)
	o.syncLimits(ctx, st, current)
	o.syncPorts(st)
	o.syncProbes(ctx, st, ctrs)
	o.killUnhealthy(st, ctrs)

	// Restart current replicas that stopped, per policy and backoff. One
	// stopped by a failed check counts as failed, whatever its exit code.
	running := 0
	for _, c := range current {
		if c.Running() || c.State == container.StatePaused {
			// A paused copy is left as it is until it is resumed.
			running++
			continue
		}
		if desired == 0 {
			continue
		}
		o.mu.Lock()
		reason, killed := st.killed[c.ID]
		o.mu.Unlock()
		retry := svc.Restart == "always" || (svc.Restart == "on-failure" && (c.ExitCode != 0 || killed))
		if !retry || time.Now().Before(st.nextTry) {
			continue
		}
		err := o.eng.Start(ctx, c.ID)
		if errors.Is(err, container.ErrVolumeFull) {
			// Not a crash: it waits for the volume to fit again.
			o.mu.Lock()
			st.failures, st.nextTry, st.lastError = 0, time.Now().Add(volumeFullWait), err.Error()
			o.mu.Unlock()
			o.noteError(st, err)
			continue
		}
		if err != nil {
			return fmt.Errorf("restart %s: %w", c.Name, err)
		}
		if !killed && len(st.replicas) == 0 && c.StartedAt != nil && c.StartedAt.Before(o.started) {
			// The first look since this server began: the copy went down
			// with the one before, which is no fault of its program.
			o.events.Normal(o.obj(st), domain.ReasonRestarted, "Started copy %s again, now that the server is back", c.Name)
			running++
			continue
		}
		o.mu.Lock()
		delete(st.killed, c.ID)
		delete(st.leaving, c.ID)
		st.restarts++
		st.failures++
		st.lastRestart = time.Now()
		st.nextTry = time.Now().Add(backoff(st.failures))
		st.lastError = fmt.Sprintf("copy %s stopped (exit code %d) and was restarted; see the logs", c.Name, c.ExitCode)
		if killed {
			st.healthRestarts++
			st.lastError = fmt.Sprintf("copy %s was restarted: its %s", c.Name, reason)
		}
		if c.OutOfMemory {
			st.lastError = fmt.Sprintf("copy %s ran out of memory (exit code %d) and was restarted", c.Name, c.ExitCode)
		} else if st.failures >= 3 {
			st.lastError = fmt.Sprintf("copies keep stopping (last exit code %d, %d restarts in a row); see the logs", c.ExitCode, st.failures)
			if killed {
				st.lastError = fmt.Sprintf("copies keep failing their checks (%d restarts in a row; last: %s)", st.failures, reason)
			}
		}
		o.mu.Unlock()
		details := map[string]any{"exitCode": c.ExitCode}
		if killed {
			details["reason"] = reason
		}
		o.audit(svc, "infra.service.replica.restarted", c.Name, details)
		o.noteRestart(st, c, killed, reason, st.failures)
		running++
	}

	image := o.imageOf(ctx, st, current) // image.go

	// Recreate: the old replicas go before new ones start (a volume only
	// one may write to, a port only one may hold).
	if svc.Strategy == domain.StrategyRecreate && len(outdated) > 0 {
		ids := make([]string, len(outdated))
		for i, c := range outdated {
			ids[i] = c.ID
		}
		err := o.letGo(ctx, st, nil, ids)
		for _, c := range outdated {
			o.audit(svc, "infra.service.replica.replaced", c.Name, nil)
		}
		if err != nil {
			return err
		}
		outdated = nil
	}

	// Scale up (also how an update starts: new replicas first).
	if len(current) < desired {
		if time.Now().Before(st.nextTry) {
			return nil
		}
		login, err := o.config.RegistryLogin(ctx, svc.WorkspaceID, svc.Image, svc.Registry)
		if err != nil {
			return fmt.Errorf("registry login: %w", err)
		}
		if image != "" && !o.hasImage(ctx, svc.WorkspaceID, image) {
			o.noteImageGone(st)
			image = ""
		}
		if image == "" {
			if err := imagepull.Ensure(ctx, o.events, o.eng, o.obj(st), svc.Image, login); err != nil {
				return err
			}
		}
		// Helpers' images are the workspace's to use, like the main one's.
		for _, h := range svc.Helpers {
			hl, err := o.config.RegistryLogin(ctx, svc.WorkspaceID, h.Image, "")
			if err != nil {
				return fmt.Errorf("helper %s: registry login: %w", h.Name, err)
			}
			if err := imagepull.Ensure(ctx, o.events, o.eng, o.obj(st), h.Image, hl); err != nil {
				return fmt.Errorf("helper %s: %w", h.Name, err)
			}
		}
		for i := len(current); i < desired; i++ {
			spec := o.spec(svc, hash)
			spec.ImageID = image
			if err := runconfig.Apply(ctx, o.config, svc.WorkspaceID, runconfig.Of(svc), &spec); err != nil {
				return fmt.Errorf("configuration: %w", err)
			}
			info, err := o.eng.Run(ctx, spec)
			if err != nil {
				return fmt.Errorf("start copy: %w", err)
			}
			if image == "" {
				image = info.ImageID
				o.keepImage(ctx, st, image)
			}
			current = append(current, info)
			running++
			details := map[string]any{"image": svc.Image}
			if names := svc.Secrets(); len(names) > 0 {
				details["secrets"] = names // names only, never values
			}
			o.audit(svc, "infra.service.replica.created", info.Name, details)
			o.noteCreated(st, info, len(outdated), hash)
			if len(outdated) > 0 {
				break // rolling update: one new replica per pass
			}
		}
	}

	// Scale down: remove the newest extras, stopped together.
	if len(current) > desired {
		extra := current[desired:]
		current = current[:desired]
		ids := make([]string, len(extra))
		for i, c := range extra {
			ids[i] = c.ID
		}
		err := o.letGo(ctx, st, nil, ids)
		for _, c := range extra {
			o.audit(svc, "infra.service.replica.removed", c.Name, nil)
		}
		if err != nil {
			return err
		}
	}

	// Retire outdated replicas once enough current ones run.
	var ready []string
	for _, c := range current {
		if info, err := o.eng.Inspect(ctx, c.ID); err == nil {
			if ok, _ := o.replicaHealth(st, info); ok {
				ready = append(ready, c.ID)
			}
		}
	}
	var replaced []string
	for _, c := range outdated {
		if len(ready) < desired && (c.Running() || c.State == container.StatePaused) && desired > 0 {
			break // keep serving with the old version until the new one runs
		}
		replaced = append(replaced, c.ID)
	}
	if len(replaced) > 0 {
		if err := o.letGo(ctx, st, ready, replaced); err != nil {
			return err
		}
		for _, c := range outdated[:len(replaced)] {
			o.audit(svc, "infra.service.replica.replaced", c.Name, nil)
		}
	}

	// Record the observed state.
	list, _ := o.eng.List(ctx, map[string]string{LabelService: svc.ID}, true)
	o.syncProbes(ctx, st, list)
	reps := make([]domain.ServiceReplica, 0, len(list))
	healthy := 0
	why := ""
	for _, c := range list {
		cur := c.Labels[container.LabelSpec] == hash
		ok, check := o.replicaHealth(st, c)
		reps = append(reps, domain.ServiceReplica{ID: c.ID, Name: c.Name, State: c.State, Current: cur, Ready: ok, ExitCode: c.ExitCode,
			StartedAt: c.StartedAt, Check: check})
		if cur && ok {
			healthy++
		}
		o.mu.Lock()
		if ps := st.probes[c.ID]; cur && ps != nil && ps.lastMsg != "" {
			why = ps.lastMsg
		}
		o.mu.Unlock()
	}
	sort.Slice(reps, func(i, j int) bool { return reps[i].Name < reps[j].Name })
	o.noteObserved(st, reps, desired)
	o.mu.Lock()
	st.replicas = reps
	maps.DeleteFunc(st.leaving, func(id string, _ bool) bool {
		return !slices.ContainsFunc(reps, func(r domain.ServiceReplica) bool { return r.ID == id })
	})
	switch {
	case healthy >= desired && desired > 0:
		st.lastError = ""
		if time.Since(st.lastRestart) >= StableAfter {
			st.failures = 0
		}
	case desired > 0 && st.lastError == "" && len(current) >= desired && runningLongEnough(list, hash) >= desired:
		st.lastError = "copies run but do not pass the readiness check"
		if why != "" {
			st.lastError += ": " + why
		}
	}
	if desired == 0 {
		st.lastError = ""
	}
	o.mu.Unlock()
	return nil
}

func runningLongEnough(list []container.Info, hash string) int {
	n := 0
	for _, c := range list {
		if c.Labels[container.LabelSpec] == hash && c.Running() && c.StartedAt != nil && time.Since(*c.StartedAt) >= MinReady {
			n++
		}
	}
	return n
}

// spec turns a service into a replica container spec.
func (o *Orchestrator) spec(svc domain.Service, hash string) container.Spec {
	suffix := strconv.FormatInt(time.Now().UnixNano()%0xfffff, 16)
	s := container.Spec{Name: svc.Name + "-" + suffix, Image: svc.Image, Cmd: svc.Command, Env: svc.Env, Hostname: svc.Name,
		MemoryMB: svc.MemoryMB, CPUs: svc.CPUs, Network: container.NetworkFor(svc.Network, svc.WorkspaceID), Aliases: []string{svc.Name},
		Labels: map[string]string{container.LabelManaged: "true", container.LabelWorkspace: svc.WorkspaceID,
			container.LabelSpec: hash, LabelService: svc.ID, container.LabelRole: "service", container.LabelLimits: svc.LimitsKey()},
		StopSignal: svc.StopSignal, StopTimeout: svc.StopTimeoutSec, LogMaxSizeMB: svc.LogMaxSizeMB, LogMaxFiles: svc.LogMaxFiles,
		Entrypoint: svc.Entrypoint, User: svc.User, WorkDir: svc.WorkDir, ReadOnly: svc.ReadOnly, DNS: svc.DNS, Hosts: svc.Hosts}
	for _, t := range svc.Tmpfs {
		s.Tmpfs = append(s.Tmpfs, container.Tmpfs{Target: t.Target, SizeMB: t.SizeMB})
	}
	s.Helpers = container.HelpersOf(svc.Helpers)
	if o.aliases != nil {
		for _, a := range o.aliases(svc) {
			if a != svc.Name {
				s.Aliases = append(s.Aliases, a)
			}
		}
	}
	for _, v := range svc.Volumes {
		s.Mounts = append(s.Mounts, container.Mount{Source: v.Source, Target: v.Target, ReadOnly: v.ReadOnly})
	}
	return s
}

// syncPorts opens, keeps or closes the service's listeners.
func (o *Orchestrator) syncPorts(st *state) {
	o.mu.Lock()
	defer o.mu.Unlock()
	want := map[int]domain.ServicePort{}
	for _, p := range st.svc.Ports {
		if p.Port > 0 { // 0: reached through domains and the service name only
			want[p.Port] = p
		}
	}
	for port, l := range st.ports {
		p, ok := want[port]
		if ok && p.Target == l.target && p.Public == l.public && l.l != nil {
			continue
		}
		if l.l != nil {
			l.l.Close()
		}
		delete(st.ports, port)
	}
	for port, p := range want {
		if _, ok := st.ports[port]; ok {
			continue
		}
		host := "127.0.0.1"
		if p.Public {
			host = "0.0.0.0"
		}
		addr := net.JoinHostPort(host, strconv.Itoa(port))
		l := &listener{target: p.Target, public: p.Public, addr: addr}
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			l.err = err.Error()
			st.ports[port] = l
			continue
		}
		l.l = ln
		st.ports[port] = l
		go o.serve(st, ln, p.Target)
	}
}

// serve balances connections to a service port over its ready replicas.
func (o *Orchestrator) serve(st *state, ln net.Listener, target int) {
	for {
		in, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer in.Close()
			ctx, cancel := context.WithTimeout(context.Background(), WakeTimeout)
			out, err := o.dialReplica(ctx, st, target)
			cancel()
			if err != nil {
				return
			}
			defer out.Close()
			pipe(in, out)
		}()
	}
}

func (o *Orchestrator) dialReplica(ctx context.Context, st *state, target int) (net.Conn, error) {
	sleeper := o.used(st)
	if sleeper {
		o.awaitReplica(ctx, st)
	} else {
		// Nothing is being woken: answer soon, whatever the caller allows.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, dialWait)
		defer cancel()
	}
	c, id, err := o.dialNow(ctx, st, target)
	// A copy that just woke counts as ready a moment before its program
	// listens (unless it has a health check): try again for a little while
	// instead of answering the waking connection with an error.
	for until := time.Now().Add(wakeDialWait); err != nil && sleeper && time.Now().Before(until) && ctx.Err() == nil; {
		time.Sleep(100 * time.Millisecond)
		c, id, err = o.dialNow(ctx, st, target)
	}
	if err != nil {
		o.released(st)
		return nil, err
	}
	return &countedConn{Conn: c, done: func() { o.ended(st, id); o.released(st) }}, nil
}

// dialNow connects to a replica that is there now and says which.
func (o *Orchestrator) dialNow(ctx context.Context, st *state, target int) (net.Conn, string, error) {
	o.mu.Lock()
	var ids, starting []string
	for _, r := range st.replicas {
		switch {
		case st.leaving[r.ID]:
		case r.Ready:
			ids = append(ids, r.ID)
		case r.State == "running":
			starting = append(starting, r.ID)
		}
	}
	o.mu.Unlock()
	if len(ids) == 0 {
		ids = starting // better than refusing while the first replica warms up
	}
	if len(ids) == 0 {
		return nil, "", errors.New("no copy is running")
	}
	start := int(st.rr.Add(1))
	last := errors.New("no copy is running")
	for i := range ids {
		id := ids[(start+i)%len(ids)]
		o.mu.Lock()
		left := st.leaving[id] // since the list was made
		if !left {
			st.conns[id]++ // before it is made, for handOver to see it
		}
		o.mu.Unlock()
		if left {
			continue
		}
		c, err := o.eng.Dial(ctx, id, target)
		if err == nil {
			return c, id, nil
		}
		o.ended(st, id)
		last = err
	}
	return nil, "", last
}

// ended notes that a connection to a copy ended.
func (o *Orchestrator) ended(st *state, id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if st.conns[id]--; st.conns[id] <= 0 {
		delete(st.conns, id)
	}
}

func pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if c, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = c.CloseWrite()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
}

func (o *Orchestrator) closeAll() {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, st := range o.svcs {
		for _, l := range st.ports {
			if l.l != nil {
				l.l.Close()
			}
		}
	}
}

func (o *Orchestrator) audit(svc domain.Service, action, target string, details map[string]any) {
	if details == nil {
		details = map[string]any{}
	}
	details["service"] = svc.Name
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = o.store.Audit(ctx, domain.AuditEvent{WorkspaceID: svc.WorkspaceID, ProjectID: svc.ProjectID, Actor: domain.ActorSystem,
		Action: action, Target: target, TargetName: target, Details: details})
}

// --- API used by nodes and HTTP handlers ---------------------------------

// Apply stores the desired state and starts reconciling it.
func (o *Orchestrator) Apply(ctx context.Context, svc domain.Service) (domain.Service, bool, error) {
	if err := o.checkQuota(ctx, svc); err != nil {
		return svc, false, err
	}
	out, changed, err := o.store.SaveService(ctx, svc)
	if err == nil && changed {
		o.Kick()
	}
	return out, changed, err
}

// quotaStore is implemented by stores that keep workspace quotas.
type quotaStore interface {
	Quota(ctx context.Context, ws string) (domain.Quota, error)
}

// checkQuota refuses a definition that would take the workspace's
// applications over its quota (domain.Quota). Every way of changing an
// application (form, file, scale, workflow node) comes through Apply.
func (o *Orchestrator) checkQuota(ctx context.Context, svc domain.Service) error {
	qs, ok := o.store.(quotaStore)
	if !ok {
		return nil
	}
	q, err := qs.Quota(ctx, svc.WorkspaceID)
	if err != nil || q.Empty() {
		return err
	}
	// A rollback brings back a definition that ran before: never refused
	// for a missing limit, only for growing past the cap.
	if !domain.IsRollback(ctx) && svc.Replicas > 0 {
		if err := q.NeedsLimits("container", svc.CPUs, svc.MemoryMB); err != nil {
			return err
		}
	}
	list, err := o.store.Services(ctx, svc.WorkspaceID, "")
	if err != nil {
		return err
	}
	var before, others domain.Usage
	for _, s := range list {
		u := domain.ServiceUsage(s)
		before = before.Add(u)
		if s.Name != svc.Name {
			others = others.Add(u)
		}
	}
	return q.Allow(before, others.Add(domain.ServiceUsage(svc)))
}

// Remove deletes a service; its containers and ports go on the next pass.
func (o *Orchestrator) Remove(ctx context.Context, workspaceID, idOrName string) (bool, error) {
	svc, err := o.store.Service(ctx, workspaceID, idOrName)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := o.store.DeleteService(ctx, workspaceID, svc.ID); err != nil {
		return false, err
	}
	o.Kick()
	return true, nil
}

// Restart replaces every replica, one at a time.
func (o *Orchestrator) Restart(ctx context.Context, workspaceID, idOrName string) (domain.Service, error) {
	svc, err := o.store.Service(ctx, workspaceID, idOrName)
	if err != nil {
		return domain.Service{}, err
	}
	now := time.Now().UTC()
	svc.RestartedAt = &now
	out, _, err := o.Apply(ctx, svc)
	return out, err
}

// RemoveReplica stops one replica of a service (by container name); the
// next pass starts another in its place.
func (o *Orchestrator) RemoveReplica(ctx context.Context, workspaceID, service, replica string) error {
	svc, err := o.store.Service(ctx, workspaceID, service)
	if err != nil {
		return err
	}
	list, err := o.eng.List(ctx, map[string]string{LabelService: svc.ID}, true)
	if err != nil {
		return err
	}
	for _, c := range list {
		if c.Name == replica {
			o.mu.Lock()
			st := o.svcs[svc.ID]
			o.mu.Unlock()
			if st == nil { // the loop has not seen it yet
				return o.retire(ctx, c.ID)
			}
			err := o.letGo(ctx, st, nil, []string{c.ID})
			o.Kick()
			return err
		}
	}
	return fmt.Errorf("%w: %s has no copy %q", domain.ErrNotFound, service, replica)
}

// Status reports the observed state of a service.
func (o *Orchestrator) Status(svc domain.Service) domain.ServiceStatus {
	o.mu.Lock()
	defer o.mu.Unlock()
	desired := svc.Replicas
	if svc.Stopped {
		desired = 0
	}
	s := domain.ServiceStatus{Desired: desired, Replicas: []domain.ServiceReplica{}, Endpoints: []domain.ServiceEndpoint{}}
	st, ok := o.svcs[svc.ID]
	if !ok {
		s.Updating = desired > 0
		return s
	}
	// Asleep only for the definition it fell asleep with: one just changed
	// is about to be woken by its update.
	if st.sleep.asleep && st.svc.SpecHash() == svc.SpecHash() {
		s.Asleep, s.Desired, desired = true, 0, 0
	}
	s.Waking = st.sleep.waking
	s.Restarts, s.LastError, s.HealthRestarts = st.restarts, st.lastError, st.healthRestarts
	s.Rollout = rolloutStatus(st, svc)
	s.Replicas = append(s.Replicas, st.replicas...)
	hash := svc.SpecHash()
	for i := range s.Replicas {
		r := &s.Replicas[i]
		// Until a pass sees the new definition, no copy runs it.
		r.Current = r.Current && st.svc.SpecHash() == hash
		if r.Current && r.Ready {
			s.Ready++
		}
		if !r.Current {
			s.Updating = true
		}
	}
	if s.Ready < desired || st.svc.SpecHash() != hash {
		s.Updating = true
	}
	for _, p := range svc.Ports {
		ep := domain.ServiceEndpoint{Target: p.Target}
		if l, ok := st.ports[p.Port]; ok {
			ep.Address, ep.Error = l.addr, l.err
		}
		s.Endpoints = append(s.Endpoints, ep)
	}
	return s
}

// WaitReady blocks until every replica runs the current spec or ctx ends.
func (o *Orchestrator) WaitReady(ctx context.Context, svc domain.Service) (domain.ServiceStatus, error) {
	o.Kick()
	for {
		cur, err := o.store.Service(ctx, svc.WorkspaceID, svc.ID)
		if err != nil {
			return domain.ServiceStatus{}, err
		}
		s := o.Status(cur)
		if !s.Updating && s.Ready >= s.Desired {
			return s, nil
		}
		select {
		case <-ctx.Done():
			if s.LastError != "" {
				return s, fmt.Errorf("service %s is not ready: %s", svc.Name, s.LastError)
			}
			return s, fmt.Errorf("service %s is not ready yet (%d of %d copies)", svc.Name, s.Ready, s.Desired)
		case <-time.After(300 * time.Millisecond):
			o.Kick()
		}
	}
}

// Logs returns the recent output of a service's replicas, newest last.
func (o *Orchestrator) Logs(ctx context.Context, svc domain.Service, tail int) ([]container.LogLine, error) {
	list, err := o.eng.List(ctx, map[string]string{LabelService: svc.ID}, true)
	if err != nil {
		return nil, err
	}
	var out []container.LogLine
	for _, c := range list {
		lines, err := o.eng.Logs(ctx, c.ID, tail)
		if err != nil {
			continue
		}
		for _, l := range lines {
			l.Text = c.Name + " | " + l.Text
			out = append(out, l)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	if tail > 0 && len(out) > tail {
		out = out[len(out)-tail:]
	}
	return out, nil
}

// DialService connects to a container port of one of a service's replicas,
// preferring ready ones. Domains use it, so a service need not publish a
// port on the server to be reachable through a domain.
func (o *Orchestrator) DialService(ctx context.Context, workspaceID, name string, port int) (net.Conn, error) {
	svc, err := o.store.Service(ctx, workspaceID, name)
	if err != nil {
		return nil, fmt.Errorf("container %s: %w", name, err)
	}
	o.mu.Lock()
	st, ok := o.svcs[svc.ID]
	o.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("container %s is starting", name)
	}
	return o.dialReplica(ctx, st, port)
}

// Get finds a service by id or name.
func (o *Orchestrator) Get(ctx context.Context, workspaceID, idOrName string) (domain.Service, error) {
	return o.store.Service(ctx, workspaceID, idOrName)
}

// List returns a workspace's services, optionally of one project.
func (o *Orchestrator) List(ctx context.Context, workspaceID, projectID string) ([]domain.Service, error) {
	return o.store.Services(ctx, workspaceID, projectID)
}
