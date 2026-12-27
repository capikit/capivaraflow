package workload

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/runconfig"
)

// Containers are kept by the orchestrator, one row each in the services
// table. Each one with ports has a service of the same name, the name
// others reach it by.

type containerKind struct{ m *Desk }
type serviceKind struct{ m *Desk }

// ref is a container as others name it ("container/web").
func ref(s domain.Service) string { return "container/" + s.Name }

// workload finds a container by name.
func (m *Desk) workload(ctx context.Context, ws, name string) (domain.Service, error) {
	if m.orch == nil {
		return domain.Service{}, desk.ErrUnavailable
	}
	s, err := m.orch.Get(ctx, ws, name)
	if err != nil {
		return domain.Service{}, fmt.Errorf("%w: container %q", domain.ErrNotFound, name)
	}
	return s, nil
}

func (k containerKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	return k.m.workloadObjects(ctx, ws)
}

func (k containerKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	s, err := k.m.workload(ctx, ws, name)
	if err != nil {
		return resource.Object{}, err
	}
	return k.m.workloadObject(ctx, s, nil, nil), nil
}

func (k containerKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt desk.Opts) error {
	return k.m.saveWorkload(ctx, ws, obj, cur, opt)
}

func (k containerKind) Remove(ctx context.Context, ws string, obj resource.Object, opt desk.Opts) error {
	return k.m.removeWorkload(ctx, ws, obj.Name)
}

func (k containerKind) Act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt desk.Opts) (any, error) {
	return k.m.workloadAction(ctx, ws, obj, action, args, opt)
}

// Comparable writes the short forms in full (a health path, a volume of its
// own), so a file applied again changes nothing.
func (k containerKind) Comparable(_ context.Context, _ string, obj resource.Object) (map[string]any, error) {
	var cs resource.ContainerSpec
	if err := resource.DecodeSpec(obj, &cs); err != nil {
		return nil, err
	}
	cs.Volumes = ownVolumes(obj.Name, cs.Volumes)
	if cs.Health != nil {
		s := domain.Service{Name: obj.Name, Image: "x", Health: healthIn(cs.Health)}
		for _, p := range cs.Port {
			s.Ports = append(s.Ports, domain.ServicePort{Target: p.Port, Name: p.Name})
		}
		if s.Normalize() == nil {
			cs.Health = healthOut(s.Health)
		}
	}
	return resource.EncodeSpec(cs), nil
}

// ownVolumes names the volumes a container asks for by path only, after it
// and the folder: db-data for /var/lib/data.
func ownVolumes(name string, list []resource.Mount) []resource.Mount {
	out := make([]resource.Mount, len(list))
	for i, v := range list {
		if v.Own() && v.Path != "" {
			v.Volume = ownVolume(name, v.Path)
		}
		v.SizeMB = 0
		out[i] = v
	}
	return out
}

var notInNames = regexp.MustCompile(`[^a-z0-9]+`)

func ownVolume(name, path string) string {
	last := strings.Trim(notInNames.ReplaceAllString(strings.ToLower(filepath.Base(path)), "-"), "-")
	if last == "" {
		last = "files"
	}
	return name + "-" + last
}

func (m *Desk) workloadObjects(ctx context.Context, ws string) ([]resource.Object, error) {
	if m.orch == nil {
		return nil, nil
	}
	list, err := m.orch.List(ctx, ws, "")
	if err != nil {
		return nil, err
	}
	vols, sizes := m.supply().VolumeNames(ctx, ws), m.supply().VolumeSizes(ctx, ws)
	out := make([]resource.Object, 0, len(list))
	for _, s := range list {
		out = append(out, m.workloadObject(ctx, s, vols, sizes))
	}
	return out, nil
}

// workloadObject turns a stored container into its object, with
// its status.
func (m *Desk) workloadObject(ctx context.Context, s domain.Service, vols map[string]string, sizes map[string]int64) resource.Object {
	if vols == nil {
		vols, sizes = m.supply().VolumeNames(ctx, s.WorkspaceID), m.supply().VolumeSizes(ctx, s.WorkspaceID)
	}
	spec := workloadSpec(s, vols)
	spec.DiskMB = diskOf(s.Name, spec.Volumes, sizes)
	o := resource.Object{Kind: "container", Name: s.Name, Project: m.records.ProjectName(ctx, s.WorkspaceID, s.ProjectID),
		Spec: resource.EncodeSpec(spec),
		Meta: &resource.Meta{CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt, CreatedBy: s.CreatedBy}}
	st := m.orch.Status(s)
	closed := ""
	for _, p := range s.Publish {
		_, _, problem := m.routes().PortState(p.Server)
		end := domain.ServiceEndpoint{Address: fmt.Sprintf(":%d", p.Server), Target: p.Port, Error: problem}
		if i := slices.IndexFunc(st.Endpoints, func(e domain.ServiceEndpoint) bool { return e.Address == "" && e.Target == p.Port }); i >= 0 {
			st.Endpoints[i] = end
		} else {
			st.Endpoints = append(st.Endpoints, end)
		}
		if problem != "" && closed == "" {
			closed = fmt.Sprintf("port %d of the server is closed: %s", p.Server, problem)
		}
	}
	o.Status = workloadStatus(s, st)
	if closed != "" && o.Status.State == resource.StateReady {
		o.Status.State, o.Status.Reason, o.Status.Message = resource.StateFailed, "PortClosed", closed
	}
	return o
}

// diskOf is what the volumes a container has of its own may hold, when they
// all hold the same.
func diskOf(name string, list []resource.Mount, sizes map[string]int64) int64 {
	size, some := int64(0), false
	for _, v := range list {
		if v.Volume != ownVolume(name, v.Path) {
			continue
		}
		if some && sizes[v.Volume] != size {
			return 0
		}
		size, some = sizes[v.Volume], true
	}
	return size
}

// resizeOwn gives the volumes of a container's own another size.
func (m *Desk) resizeOwn(ctx context.Context, ws, name string, list []resource.Mount, sizeMB int64, opt desk.Opts) error {
	vols := m.supply().VolumeOps()
	for _, v := range list {
		if v.Volume != ownVolume(name, v.Path) {
			continue
		}
		cur, err := vols.Get(ctx, ws, v.Volume)
		if errors.Is(err, domain.ErrNotFound) {
			continue // made in this very change, with its size
		}
		if err != nil {
			return err
		}
		next := cur
		next.Spec = map[string]any{"sizeMb": sizeMB}
		if err := vols.Save(ctx, ws, next, &cur, opt); err != nil {
			return err
		}
	}
	return nil
}

// workloadSpec is the spec of a container as its file shows it.
func workloadSpec(s domain.Service, vols map[string]string) resource.ContainerSpec {
	c := containerOut(s.Image, s.Registry, s.Command, s.Env, s.SecretEnv, s.Files, s.Volumes, s.Network, s.MemoryMB, s.CPUs, s.Lifecycle, vols)
	c.Runtime, c.Helpers = s.Runtime, helpersOut(s.Helpers, vols)
	n := s.Replicas
	cs := resource.ContainerSpec{Container: c, Health: healthOut(s.Health), Copies: &n, Stopped: s.Stopped, Strategy: s.Strategy,
		ProgressDeadlineSec: s.ProgressDeadlineSec, AutoRollback: s.AutoRollback, SleepAfterMin: s.SleepAfterMin,
		Template: s.Template, With: s.With, Login: s.Login}
	if s.Restart != "always" {
		cs.Restart = s.Restart
	}
	for _, p := range s.Ports {
		cs.Port = append(cs.Port, resource.Port{Port: p.Target, Name: p.Name})
	}
	for _, p := range s.Publish {
		cs.Publish = append(cs.Publish, resource.PublishedPort{Server: p.Server, Port: p.Port})
	}
	return cs
}

// workloadStatus says what a container is doing.
func workloadStatus(s domain.Service, st domain.ServiceStatus) *resource.Status {
	out := &resource.Status{Summary: fmt.Sprintf("%d/%d ready", st.Ready, st.Desired), Details: st}
	ro := domain.RolloutStatus{}
	if st.Rollout != nil {
		ro = *st.Rollout
	}
	switch {
	case st.Asleep && !s.Stopped:
		out.State, out.Reason, out.Summary = resource.StateIdle, "Asleep", "asleep: the next connection wakes it"
	case s.Stopped || st.Desired == 0:
		out.State, out.Summary = resource.StateStopped, "stopped"
		if !s.Stopped {
			out.Summary = "0 copies"
		}
	case ro.State == domain.RolloutFailed:
		out.State, out.Reason, out.Message = resource.StateFailed, "RolloutFailed", ro.Reason
		if st.Ready == 0 && st.LastError != "" {
			// Nothing runs: what goes wrong says more than that the
			// version was given up on.
			out.Reason, out.Message = errorReason(st.LastError), st.LastError
		}
	case st.Ready >= st.Desired && !st.Updating:
		out.State = resource.StateReady
	case st.LastError != "":
		out.State, out.Reason, out.Message = resource.StateFailed, errorReason(st.LastError), st.LastError
		if st.Ready > 0 {
			out.State = resource.StateProgressing
		}
	default:
		out.State = resource.StateProgressing
		out.Reason = "Starting"
		if st.Ready > 0 {
			out.Reason = "Updating"
		}
	}
	if ro.State == domain.RolloutRolledBack && out.Message == "" && (out.State == resource.StateReady || out.State == resource.StateProgressing) {
		// The version before works, or is about to: only the update failed.
		out.Reason = "RolledBack"
		out.Message = fmt.Sprintf("%s; version %d is back in its place", strings.Replace(ro.Reason, ": ", " was refused: ", 1), ro.RestoredFrom)
	}
	// One that will not be started again (restart never, or on-failure
	// after a clean end) has ended: stopped when it ended well, failed
	// otherwise. It is not "starting" forever.
	if !s.Stopped && s.Restart != "" && s.Restart != "always" && len(st.Replicas) > 0 && st.Ready == 0 {
		r := st.Replicas[0]
		if r.State == "exited" && (s.Restart == "never" || r.ExitCode == 0) {
			out.Summary = fmt.Sprintf("ended (exit %d)", r.ExitCode)
			out.Reason, out.Message = "Completed", ""
			out.State = resource.StateStopped
			if r.ExitCode != 0 {
				out.State, out.Reason = resource.StateFailed, "Ended"
				out.Message = fmt.Sprintf("it ended with exit code %d and is not started again (restart: %s)", r.ExitCode, s.Restart)
			}
			return out
		}
	}
	paused, live := 0, 0
	for _, r := range st.Replicas {
		switch r.State {
		case container.StatePaused:
			paused++
			live++
		case "running":
			live++
		}
	}
	if paused > 0 && out.State != resource.StateStopped && out.State != resource.StateFailed {
		out.Summary = fmt.Sprintf("%d/%d ready, %d paused", st.Ready, st.Desired, paused)
		// Paused is the state only when every running copy is: the others
		// can still be entered, signalled or paused.
		if paused == live {
			out.State, out.Reason = resource.StateProgressing, "Paused"
			out.Message = "its copies are paused: resume them to go on"
		}
	}
	if s.Restart != "" && s.Restart != "always" && out.State == resource.StateStopped && len(st.Replicas) > 0 {
		r := st.Replicas[0]
		if r.State == "exited" {
			out.Summary = fmt.Sprintf("ended (exit %d)", r.ExitCode)
		}
	}
	return out
}

// errorReason turns an error into a short code a list shows.
func errorReason(msg string) string {
	l := strings.ToLower(msg)
	switch {
	case strings.Contains(l, "ran out of memory"):
		return "OutOfMemory"
	case strings.Contains(l, container.ErrVolumeFull.Error()):
		return "VolumeFull"
	case strings.Contains(l, "pull") || strings.Contains(l, "manifest") || strings.Contains(l, "image"):
		return "ImageError"
	case strings.Contains(l, "secret") || strings.Contains(l, "config"):
		return "ConfigError"
	case strings.Contains(l, "quota") || strings.Contains(l, "limit"):
		return "QuotaExceeded"
	case strings.Contains(l, "exit") || strings.Contains(l, "crash"):
		return "CrashLoop"
	}
	return "Error"
}

// containerOut is the container part of a spec.
func containerOut(image, registry string, cmd []string, env map[string]string, secretEnv map[string]domain.SecretRef, files []domain.ConfigFile,
	vols []domain.ServiceVolume, network string, mem int64, cpus float64, lc domain.Lifecycle, volNames map[string]string) resource.Container {
	c := resource.Container{Image: image, Registry: registry, Command: cmd, MemoryMB: mem, CPUs: cpus,
		StopSignal: lc.StopSignal, StopTimeoutSec: lc.StopTimeoutSec, LogMaxSizeMB: lc.LogMaxSizeMB, LogMaxFiles: lc.LogMaxFiles}
	if network != domain.NetworkDefault {
		c.Network = network
	}
	if len(env)+len(secretEnv) > 0 {
		c.Env = map[string]resource.EnvVar{}
		for k, v := range env {
			c.Env[k] = resource.EnvVar{Value: v}
		}
		for k, r := range secretEnv {
			c.Env[k] = resource.EnvVar{Secret: r.Secret, Config: r.Config, Key: r.Key}
		}
	}
	for _, f := range files {
		c.Files = append(c.Files, resource.File{Path: f.Path, Content: f.Content, Secret: f.Secret, Config: f.Config, Key: f.Key, Mode: f.Mode})
	}
	c.Volumes = mountsOut(vols, volNames)
	return c
}

func healthOut(h *domain.ServiceHealth) *resource.Health {
	if h == nil {
		return nil
	}
	return &resource.Health{Startup: probeOut(h.Startup), Readiness: probeOut(h.Readiness), Liveness: probeOut(h.Liveness)}
}

func healthIn(h *resource.Health) *domain.ServiceHealth {
	if h == nil {
		return nil
	}
	return &domain.ServiceHealth{Startup: probeIn(h.Startup), Readiness: probeIn(h.Readiness), Liveness: probeIn(h.Liveness)}
}

func probeOut(p *domain.Probe) *resource.Probe {
	if p == nil {
		return nil
	}
	return &resource.Probe{Type: p.Type, Path: p.Path, Port: p.Port, Command: p.Command, InitialDelaySec: p.InitialDelaySec,
		PeriodSec: p.PeriodSec, TimeoutSec: p.TimeoutSec, FailureThreshold: p.FailureThreshold}
}

func probeIn(p *resource.Probe) *domain.Probe {
	if p == nil {
		return nil
	}
	return &domain.Probe{Type: p.Type, Path: p.Path, Port: p.Port, Command: p.Command, InitialDelaySec: p.InitialDelaySec,
		PeriodSec: p.PeriodSec, TimeoutSec: p.TimeoutSec, FailureThreshold: p.FailureThreshold}
}

// containerIn is what a container part becomes: the variables, files and
// mounts as the engine side keeps them. Volumes and networks must exist.
type containerParts struct {
	env       map[string]string
	secretEnv map[string]domain.SecretRef
	files     []domain.ConfigFile
	vols      []domain.ServiceVolume
	network   string
	lifecycle domain.Lifecycle
	helpers   []domain.Helper
}

// mountsIn checks the volumes a container mounts and turns their names into
// the engine's.
func (m *Desk) mountsIn(ctx context.Context, ws string, list []resource.Mount) ([]domain.ServiceVolume, error) {
	var out []domain.ServiceVolume
	for _, v := range list {
		if v.Path == "" || !strings.HasPrefix(v.Path, "/") {
			return nil, domain.Invalid("volumes", fmt.Sprintf("%s: mount it at an absolute path, like data:/var/lib/data", v.String()))
		}
		if v.HostPath != "" {
			if v.Volume != "" {
				return nil, domain.Invalid("volumes", "a mount is a volume or a server folder, not both")
			}
			out = append(out, domain.ServiceVolume{Source: v.HostPath, Target: v.Path, ReadOnly: v.ReadOnly})
			continue
		}
		ref, err := m.supply().VolumeRef(ctx, ws, v.Volume)
		if _, ok := desk.Planned(ctx, "volume", v.Volume); ok && errors.Is(err, domain.ErrNotFound) {
			ref, err = v.Volume, nil // the dry run would have made it
		}
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.Invalid("volumes", fmt.Sprintf("there is no volume %q; create it first (capi volume create %s)", v.Volume, v.Volume))
		}
		if err != nil {
			return nil, err
		}
		out = append(out, domain.ServiceVolume{Source: ref, Target: v.Path, ReadOnly: v.ReadOnly})
	}
	return out, nil
}

// mountsOut names the volumes a container mounts the way people wrote them.
func mountsOut(vols []domain.ServiceVolume, volNames map[string]string) []resource.Mount {
	var out []resource.Mount
	for _, v := range vols {
		mt := resource.Mount{Path: v.Target, ReadOnly: v.ReadOnly}
		if filepath.IsAbs(v.Source) {
			mt.HostPath = v.Source
		} else if n, ok := volNames[v.Source]; ok {
			mt.Volume = n
		} else {
			mt.Volume = v.Source
		}
		out = append(out, mt)
	}
	return out
}

// helpersOut is a container's helpers as the catalog shows them.
func helpersOut(hs []domain.Helper, volNames map[string]string) []resource.Helper {
	var out []resource.Helper
	for _, h := range hs {
		out = append(out, resource.Helper{Name: h.Name, Image: h.Image, Command: h.Command, Env: h.Env, Volumes: mountsOut(h.Volumes, volNames), Once: h.Once})
	}
	return out
}

func (m *Desk) containerIn(ctx context.Context, ws string, c resource.Container) (containerParts, error) {
	p := containerParts{network: c.Network,
		lifecycle: domain.Lifecycle{StopSignal: c.StopSignal, StopTimeoutSec: c.StopTimeoutSec, LogMaxSizeMB: c.LogMaxSizeMB, LogMaxFiles: c.LogMaxFiles}}
	for k, v := range c.Env {
		switch {
		case v.Secret != "" || v.Config != "":
			if p.secretEnv == nil {
				p.secretEnv = map[string]domain.SecretRef{}
			}
			p.secretEnv[k] = domain.SecretRef{Secret: v.Secret, Config: v.Config, Key: v.Key}
		case v.Key != "":
			return p, domain.Invalid("env", fmt.Sprintf("%s: a key needs a secret or a config", k))
		default:
			if p.env == nil {
				p.env = map[string]string{}
			}
			p.env[k] = v.Value
		}
	}
	for _, f := range c.Files {
		p.files = append(p.files, domain.ConfigFile{Path: f.Path, Content: f.Content, Secret: f.Secret, Config: f.Config, Key: f.Key, Mode: f.Mode})
	}
	var err error
	if p.vols, err = m.mountsIn(ctx, ws, c.Volumes); err != nil {
		return p, err
	}
	for _, h := range c.Helpers {
		vols, err := m.mountsIn(ctx, ws, h.Volumes)
		if err != nil {
			return p, err
		}
		p.helpers = append(p.helpers, domain.Helper{Name: h.Name, Image: h.Image, Command: h.Command, Env: h.Env, Volumes: vols, Once: h.Once})
	}
	n, err := domain.NormalizeNetwork(c.Network)
	if err != nil {
		return p, err
	}
	p.network = n
	if n != domain.NetworkDefault && n != domain.NetworkNone && n != domain.NetworkHost {
		err := m.supply().HasNetwork(ctx, ws, n)
		if errors.Is(err, domain.ErrNotFound) && desk.IsPlanned(ctx, "network", n) {
			err = nil // the dry run would have made it
		}
		if errors.Is(err, domain.ErrNotFound) {
			return p, domain.Invalid("network", fmt.Sprintf("there is no network %q; create it first (capi infra network create %s)", n, n))
		} else if err != nil {
			return p, err
		}
	}
	return p, nil
}

// makeOwnVolumes makes the volumes a container has of its own (named by
// path only) and says which name each got.
func (m *Desk) makeOwnVolumes(ctx context.Context, ws string, obj resource.Object, list []resource.Mount, diskMB int64, opt desk.Opts) ([]resource.Mount, error) {
	named := ownVolumes(obj.Name, list)
	paths := map[string]string{}
	for i, v := range list {
		if !v.Own() || v.Path == "" {
			continue
		}
		name := named[i].Volume
		if other, ok := paths[name]; ok {
			return nil, domain.Invalid("volumes", fmt.Sprintf("%s and %s would be one volume (%s): give one of them a name, NAME:%s", other, v.Path, name, v.Path))
		}
		paths[name] = v.Path
		if len(name) > 63 {
			return nil, domain.Invalid("volumes", fmt.Sprintf("the name of the volume of %s would be too long: give it one, NAME:%s", v.Path, v.Path))
		}
		if _, err := m.supply().VolumeRef(ctx, ws, name); err == nil {
			continue // it has it already
		} else if !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
		vol := resource.Object{Kind: "volume", Name: name, Project: obj.Project, Spec: map[string]any{}}
		if v.SizeMB == 0 {
			v.SizeMB = diskMB
		}
		if v.SizeMB != 0 {
			vol.Spec["sizeMb"] = v.SizeMB
		}
		if err := m.supply().VolumeOps().Save(ctx, ws, vol, nil, opt); err != nil {
			return nil, err
		}
		if p, ok := desk.PlanFrom(ctx); ok && opt.DryRun {
			p.Add(vol)
		}
	}
	return named, nil
}

// saveWorkload stores a container.
func (m *Desk) saveWorkload(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt desk.Opts) error {
	if m.orch == nil {
		return desk.ErrUnavailable
	}
	if cur == nil {
		if _, _, ok := m.labelService(ctx, ws, obj.Name); ok {
			return fmt.Errorf("%w: a service is already named %q, and others reach a container by its name", domain.ErrConflict, obj.Name)
		}
	}
	var cs resource.ContainerSpec
	if err := resource.DecodeSpec(obj, &cs); err != nil {
		return err
	}
	svc := domain.Service{WorkspaceID: ws, Name: obj.Name, CreatedBy: opt.UserID, Replicas: 1, Restart: cs.Restart, Stopped: cs.Stopped,
		Strategy: cs.Strategy, SleepAfterMin: cs.SleepAfterMin}
	if cs.Copies != nil {
		svc.Replicas = *cs.Copies
	}
	svc.ProgressDeadlineSec, svc.AutoRollback = cs.ProgressDeadlineSec, cs.AutoRollback
	svc.Template, svc.With, svc.Login = cs.Template, cs.With, cs.Login
	c := cs.Container
	svc.Image, svc.Registry, svc.Command, svc.MemoryMB, svc.CPUs = c.Image, c.Registry, c.Command, c.MemoryMB, c.CPUs
	svc.Runtime, svc.Health = c.Runtime, healthIn(cs.Health)
	for _, p := range cs.Port {
		svc.Ports = append(svc.Ports, domain.ServicePort{Target: p.Port, Name: p.Name})
	}
	for _, p := range cs.Publish {
		if !slices.ContainsFunc(cs.Port, func(o resource.Port) bool { return o.Port == p.Port }) {
			return domain.Invalid("publish", fmt.Sprintf("the container listens on no port %d: write it in port too", p.Port))
		}
		svc.Publish = append(svc.Publish, domain.PublishedPort{Server: p.Server, Port: p.Port})
	}
	if len(svc.Publish) > 0 {
		publishing.Lock() // two containers cannot take a port at once
		defer publishing.Unlock()
		if err := m.routes().PortsFree(ctx, ws, svc.Name, svc.Publish); err != nil {
			return err
		}
	}
	var err error
	if svc.ProjectID, err = m.records.ProjectRef(ctx, ws, obj.Project); err != nil {
		return err
	}
	// What can be refused is, before a volume is made for it.
	first := svc
	if err := first.Normalize(); err != nil {
		return err
	}
	if opt.DryRun {
		if _, ok := desk.PlanFrom(ctx); !ok {
			ctx, _ = desk.WithPlan(ctx) // the volumes of its own are in it
		}
	}
	if c.Volumes, err = m.makeOwnVolumes(ctx, ws, obj, c.Volumes, cs.DiskMB, opt); err != nil {
		return err
	}
	if cur != nil {
		var was resource.ContainerSpec
		if err := resource.DecodeSpec(*cur, &was); err == nil && was.DiskMB != cs.DiskMB {
			if err := m.resizeOwn(ctx, ws, obj.Name, c.Volumes, cs.DiskMB, opt); err != nil {
				return err
			}
		}
	}
	parts, err := m.containerIn(ctx, ws, c)
	if err != nil {
		return err
	}
	svc.Env, svc.SecretEnv, svc.Files, svc.Volumes, svc.Network, svc.Lifecycle = parts.env, parts.secretEnv, parts.files, parts.vols, parts.network, parts.lifecycle
	svc.Helpers = parts.helpers
	ctx = withSource(ctx, domain.RevisionAPI, opt.UserID)
	if opt.DryRun {
		return m.checkService(ctx, svc)
	}
	was, _ := m.orch.Get(ctx, ws, svc.Name)
	if _, _, err = m.SaveService(ctx, svc); err != nil {
		return err
	}
	if len(svc.Publish)+len(was.Publish) > 0 {
		return m.routes().Reload(ctx)
	}
	return nil
}

var publishing sync.Mutex

// readBy are the secrets and configs a container reads, and the one its
// login names: whoever names a secret there could have it sent to a program
// of theirs.
func readBy(s domain.Service) []string {
	out := s.Secrets()
	if s.Login != nil && s.Login.Secret != "" {
		out = append(out, "secret/"+s.Login.Secret)
	}
	return out
}

// checkService checks a container without saving it.
func (m *Desk) checkService(ctx context.Context, svc domain.Service) error {
	var before []string
	if cur, err := m.orch.Get(ctx, svc.WorkspaceID, svc.Name); err == nil {
		before = readBy(cur)
	}
	if err := svc.Normalize(); err != nil {
		return err
	}
	if err := m.checkSecrets(ctx, svc.WorkspaceID, before, readBy(svc), runconfig.Of(svc)); err != nil {
		return err
	}
	return m.checkRegistry(ctx, svc.WorkspaceID, svc.Image, svc.Registry)
}

// removeWorkload deletes a container; what leads to it is left pointing nowhere, and
// says so.
func (m *Desk) removeWorkload(ctx context.Context, ws, name string) error {
	if m.orch == nil {
		return desk.ErrUnavailable
	}
	was, _ := m.orch.Get(ctx, ws, name)
	_, err := m.orch.Remove(ctx, ws, name)
	if err == nil && len(was.Publish) > 0 {
		err = m.routes().Reload(ctx) // its ports close
	}
	return err
}

// workloadAction does a container's action.
func (m *Desk) workloadAction(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt desk.Opts) (any, error) {
	s, err := m.workload(ctx, ws, obj.Name)
	if err != nil {
		return nil, err
	}
	switch action {
	case "restart":
		if s.Stopped {
			return nil, fmt.Errorf("%w: container %q is turned off: start it instead", domain.ErrConflict, s.Name)
		}
		if s.Replicas == 0 {
			return nil, fmt.Errorf("%w: container %q has 0 copies: edit copies to run it", domain.ErrConflict, s.Name)
		}
		if opt.DryRun {
			return desk.Done(*resource.KindOf("container"), *obj, desk.ActUpdated, nil, opt), nil
		}
		info := domain.RevisionInfo{Source: domain.RevisionAPI, Actor: opt.UserID, Reason: "restart"}
		if _, err := m.orch.Restart(domain.WithRevisionInfo(ctx, info), ws, s.Name); err != nil {
			return nil, err
		}
		return map[string]any{"message": fmt.Sprintf("container %q is restarting: its copies are replaced", s.Name)}, nil
	case "stop", "start":
		if action == "start" && !s.Stopped {
			if s.Replicas == 0 {
				return nil, fmt.Errorf("%w: container %q has 0 copies: edit copies to run it", domain.ErrConflict, s.Name)
			}
			return nil, fmt.Errorf("%w: container %q is already running", domain.ErrConflict, s.Name)
		}
		if action == "stop" && s.Stopped {
			return nil, fmt.Errorf("%w: container %q is already turned off", domain.ErrConflict, s.Name)
		}
		return m.edit(ctx, ws, "container", s.Name, resource.Object{Spec: map[string]any{"stopped": action == "stop"}}, opt)
	case "logs":
		lines, err := m.WorkloadLogs(ctx, s, desk.ArgString(args, "copy"), desk.ArgInt(args, "tail"))
		if err != nil {
			return nil, err
		}
		return lines, nil
	case "exec":
		return m.execIn(ctx, s, desk.ArgString(args, "copy"), argStrings(args, "command"))
	case "request":
		return m.Request(ctx, ws, s.Name, desk.ArgInt(args, "port"), desk.ArgString(args, "method"), desk.ArgString(args, "path"), desk.ArgString(args, "body"))
	case "visits":
		return m.routes().Visits(ctx, ws, ref(s), args)
	case "events":
		return m.objectEvents(ctx, ws, domain.EventKindApplication, s.Name)
	case "revisions":
		return m.revisionList(ctx, ws, s)
	case "rollback":
		if opt.DryRun {
			return desk.Done(*resource.KindOf("container"), *obj, desk.ActUpdated, nil, opt), nil
		}
		ctx = withSource(ctx, domain.RevisionAPI, opt.UserID)
		out, rev, err := m.Rollback(ctx, ws, s.Name, desk.ArgInt(args, "revision"))
		if err != nil {
			return nil, err
		}
		return map[string]any{"message": fmt.Sprintf("container %q goes back to version %d (now version %d)", out.Name, rev.Number, out.Revision)}, nil
	case "pause", "resume", "signal":
		return m.controlCopies(ctx, s, action, desk.ArgString(args, "copy"), desk.ArgString(args, "signal"), opt)
	case "shell", "port-forward":
		return nil, domain.Invalid("action", action+" needs a live connection: use the CLI (capi container "+action+" NAME) or the web interface")
	}
	return nil, domain.Invalid("action", "unknown action "+action)
}

func argStrings(args map[string]any, k string) []string {
	switch v := args[k].(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			out = append(out, fmt.Sprint(e))
		}
		return out
	case string:
		if v == "" {
			return nil
		}
		return []string{"sh", "-c", v}
	}
	return nil
}

// LogLine is one line of a copy's output.
type LogLine struct {
	Copy   string    `json:"copy"`
	Time   time.Time `json:"time"`
	Stream string    `json:"stream,omitempty"`
	Text   string    `json:"text"`
}

// WorkloadLogs returns the last lines of a container's copies (of one when
// which is set), oldest first.
func (m *Desk) WorkloadLogs(ctx context.Context, s domain.Service, which string, tail int) ([]LogLine, error) {
	if tail <= 0 {
		tail = 200
	}
	ctrs, err := m.copyContainers(ctx, s, which)
	if err != nil {
		return nil, err
	}
	var out []LogLine
	for _, c := range ctrs {
		lines, err := m.engine.Logs(ctx, c.ID, tail)
		if err != nil {
			continue
		}
		for _, l := range lines {
			out = append(out, LogLine{Copy: c.Name, Time: l.Time, Stream: l.Stream, Text: l.Text})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	if len(out) > tail {
		out = out[len(out)-tail:]
	}
	if out == nil {
		out = []LogLine{}
	}
	return out, nil
}

// copyContainers lists the running containers of a container's copies (one's
// when which is set), newest first.
func (m *Desk) copyContainers(ctx context.Context, s domain.Service, which string) ([]container.Info, error) {
	if m.engine == nil {
		return nil, desk.ErrUnavailable
	}
	list, err := m.engine.List(ctx, map[string]string{"io.capivaraflow.service": s.ID}, true)
	if err != nil {
		return nil, err
	}
	if which == "" {
		return list, nil
	}
	for _, c := range list {
		if c.Name == which {
			return []container.Info{c}, nil
		}
	}
	return nil, fmt.Errorf("%w: container %s has no copy %q", domain.ErrNotFound, s.Name, which)
}

// CopyContainer is the running container a terminal, an exec or a copy of
// files reaches: the named copy, or the first ready one.
func (m *Desk) CopyContainer(ctx context.Context, ws, name, which string) (string, error) {
	s, err := m.workload(ctx, ws, name)
	if err != nil {
		return "", err
	}
	if which != "" {
		ctrs, err := m.copyContainers(ctx, s, which)
		if err != nil {
			return "", err
		}
		return ctrs[0].ID, nil
	}
	st := m.orch.Status(s)
	for _, r := range st.Replicas {
		if r.Ready {
			return r.ID, nil
		}
	}
	for _, r := range st.Replicas {
		if r.State == "running" {
			return r.ID, nil
		}
	}
	return "", domain.Invalid("copy", fmt.Sprintf("container %s has no running copy", name))
}

// ExecResult is what a command run in a copy printed.
type ExecResult struct {
	Copy     string `json:"copy"`
	ExitCode int    `json:"exitCode"`
	Output   string `json:"output"`
}

func (m *Desk) execIn(ctx context.Context, s domain.Service, which string, cmd []string) (ExecResult, error) {
	if len(cmd) == 0 {
		return ExecResult{}, domain.Invalid("command", "say what to run")
	}
	ex, ok := m.engine.(container.Execer)
	if !ok {
		return ExecResult{}, domain.Invalid("command", "this server's engine cannot run commands in containers")
	}
	id, err := m.CopyContainer(ctx, s.WorkspaceID, s.Name, which)
	if err != nil {
		return ExecResult{}, err
	}
	var buf limitedBuffer
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	code, err := ex.Exec(ctx, id, container.ExecSpec{Cmd: cmd, Stdout: &buf, Stderr: &buf})
	if err != nil {
		return ExecResult{}, err
	}
	return ExecResult{Copy: which, ExitCode: code, Output: buf.String()}, nil
}

// limitedBuffer keeps the first 256 KiB written. Standard output and
// error are copied into it at the same time, so writes are locked; it
// has no ReadFrom, so io.Copy goes through Write and its limit.
type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := 256<<10 - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *limitedBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Len()
}

// Dial connects to a port of a container's copies, the way its
// service does (port 0: the first).
func (m *Desk) Dial(ctx context.Context, ws, name string, port int) (net.Conn, error) {
	if m.orch == nil {
		return nil, desk.ErrUnavailable
	}
	s, err := m.orch.Get(ctx, ws, name)
	if err != nil {
		if _, spec, ok := m.labelService(ctx, ws, name); ok {
			if port == 0 && len(spec.Ports) > 0 {
				port = spec.Ports[0].Port
			}
			return m.DialService(ctx, ws, name, port)
		}
		return nil, fmt.Errorf("%w: service %q", domain.ErrNotFound, name)
	}
	if port == 0 {
		if len(s.Ports) == 0 {
			return nil, domain.Invalid("port", fmt.Sprintf("%s has no ports; say which one", name))
		}
		port = s.Ports[0].Target
	}
	return m.orch.DialService(ctx, ws, name, port)
}

// RequestResult is the answer to a request sent from inside.
type RequestResult struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	// Truncated: the body was longer than what is shown.
	Truncated bool `json:"truncated,omitempty"`
}

// Request sends an HTTP request to a container's service from inside
// capivaraflow and returns the answer (the first 64 KiB of the body).
func (m *Desk) Request(ctx context.Context, ws, name string, port int, method, path, body string) (RequestResult, error) {
	if method == "" {
		method = http.MethodGet
	}
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return m.Dial(ctx, ws, name, port) },
		DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	cl := &http.Client{Transport: tr, Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(method), "http://"+name+path, strings.NewReader(body))
	if err != nil {
		return RequestResult{}, domain.Invalid("path", err.Error())
	}
	resp, err := cl.Do(req)
	if err != nil {
		return RequestResult{}, fmt.Errorf("request to %s: %w", name, err)
	}
	defer resp.Body.Close()
	const max = 64 << 10
	b, _ := io.ReadAll(io.LimitReader(resp.Body, max+1))
	out := RequestResult{Status: resp.StatusCode, Headers: map[string]string{}, Body: string(b)}
	if len(b) > max {
		out.Body, out.Truncated = string(b[:max]), true
	}
	for k, v := range resp.Header {
		out.Headers[k] = strings.Join(v, ", ")
	}
	return out, nil
}

// FollowLogs writes a container's new output to w as it comes, one
// "copy | line" per line, until ctx ends; without follow it writes the last
// tail lines and returns.
func (m *Desk) FollowLogs(ctx context.Context, ws, name, which string, tail int, follow bool, w io.Writer, flush func()) error {
	s, err := m.workload(ctx, ws, name)
	if err != nil {
		return err
	}
	lines, err := m.WorkloadLogs(ctx, s, which, tail)
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(w)
	last := time.Time{}
	seen := map[string]bool{}
	emit := func(l LogLine) {
		key := l.Copy + l.Time.String() + l.Text
		if seen[key] {
			return
		}
		seen[key] = true
		fmt.Fprintf(bw, "%s | %s\n", l.Copy, l.Text)
		if l.Time.After(last) {
			last = l.Time
		}
	}
	for _, l := range lines {
		emit(l)
	}
	_ = bw.Flush()
	flush()
	for follow {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
		lines, err := m.WorkloadLogs(ctx, s, which, 500)
		if err != nil {
			return err
		}
		if len(seen) > 20000 {
			seen = map[string]bool{}
		}
		for _, l := range lines {
			if !l.Time.Before(last) {
				emit(l)
			}
		}
		_ = bw.Flush()
		flush()
	}
	return nil
}

func (m *Desk) serviceObject(ctx context.Context, s domain.Service) resource.Object {
	owner := ref(s)
	spec := resource.ServiceSpec{Selector: owner}
	ports := make([]string, 0, len(s.Ports))
	for _, p := range s.Ports {
		spec.Ports = append(spec.Ports, resource.Port{Port: p.Target, Name: p.Name})
		ports = append(ports, fmt.Sprintf("%s:%d", s.Name, p.Target))
	}
	st := m.orch.Status(s)
	status := &resource.Status{State: resource.StateReady, Summary: fmt.Sprintf("%s (%d ready)", strings.Join(ports, ", "), st.Ready),
		Details: map[string]any{"address": ports, "ready": st.Ready}}
	switch {
	case st.Asleep:
		// Asleep is not broken: a connection to the service wakes it.
		status.State, status.Reason = resource.StateIdle, "Asleep"
		status.Summary = strings.Join(ports, ", ") + " (asleep: a connection wakes it)"
	case st.Ready == 0:
		status.State, status.Reason = resource.StateProgressing, "NoReadyCopies"
		status.Message = "no copy of " + s.Name + " is ready to answer"
		if s.Stopped {
			status.State = resource.StateStopped
		}
	}
	return resource.Object{Kind: "service", Name: s.Name, Project: m.records.ProjectName(ctx, s.WorkspaceID, s.ProjectID),
		Spec: resource.EncodeSpec(spec), Status: status, Meta: &resource.Meta{Owner: owner, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt}}
}

// Version is one version of a container as people see it: when, by whom
// and from where, what changed, how its rollout went, and its fields as
// the file shows them.
type Version struct {
	Number       int            `json:"number"`
	Current      bool           `json:"current,omitempty"`
	CreatedAt    time.Time      `json:"createdAt"`
	Source       string         `json:"source"`
	By           string         `json:"by,omitempty"`
	Changes      []string       `json:"changes"`
	RestoredFrom int            `json:"restoredFrom,omitempty"`
	State        string         `json:"state"`
	Reason       string         `json:"reason,omitempty"`
	Spec         map[string]any `json:"spec"`
}

// revisionList lists a container's versions, newest first.
func (m *Desk) revisionList(ctx context.Context, ws string, s domain.Service) ([]Version, error) {
	revs, err := m.Revisions(ctx, ws, s.Name)
	if err != nil {
		return nil, err
	}
	vols := m.supply().VolumeNames(ctx, ws)
	names := map[string]string{}
	out := make([]Version, 0, len(revs))
	for _, r := range revs {
		v := Version{Number: r.Number, Current: r.Number == s.Revision, CreatedAt: r.CreatedAt, Source: r.Source,
			Changes: r.Changes, RestoredFrom: r.RestoredFrom, State: r.State, Reason: r.Reason,
			Spec: resource.EncodeSpec(workloadSpec(r.Spec, vols))}
		if v.Changes == nil {
			v.Changes = []string{}
		}
		if r.Actor != "" && r.Actor != "system" {
			if _, ok := names[r.Actor]; !ok {
				if u, err := m.store.UserByID(ctx, r.Actor); err == nil {
					names[r.Actor] = u.Name
				}
			}
			v.By = names[r.Actor]
		} else {
			v.By = r.Actor
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number > out[j].Number })
	return out, nil
}
