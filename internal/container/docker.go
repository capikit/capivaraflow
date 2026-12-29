package container

import (
	"capivaraflow/internal/signals"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/docker"
	"capivaraflow/internal/oci"
)

// Docker runs capivaraflow's containers on a Docker daemon instead of the
// built-in engine.
type Docker struct{ C *docker.Client }

func (d Docker) Name() string { return "docker" }

func (d Docker) EnsureImage(ctx context.Context, image string, auth Auth, always bool, progress Progress) error {
	if !always {
		if ok, err := d.C.ImageExists(ctx, image); err != nil || ok {
			return err
		}
	}
	if progress != nil {
		progress("pulling %s", image)
	}
	var a map[string]string
	if auth.Username != "" {
		a = map[string]string{"username": auth.Username, "password": auth.Password}
	}
	err := d.C.PullImage(ctx, image, a)
	if err != nil && dockerDenied(err) {
		return fmt.Errorf("%w (%w)", err, oci.ErrUnauthorized)
	}
	return err
}

// dockerDenied tells a pull the registry refused from other failures; the
// daemon only says so in words ("pull access denied", "unauthorized").
func dockerDenied(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, s := range []string{"unauthorized", "access denied", "denied:", "docker login", "authentication required"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

func (d Docker) spec(s Spec) docker.ContainerSpec {
	ds := docker.ContainerSpec{Name: s.Name, Image: s.Image, Cmd: s.Cmd, Entrypoint: s.Entrypoint, Env: s.Env,
		Labels: s.Labels, WorkingDir: s.WorkDir, User: s.User, MemoryMB: s.MemoryMB, CPUs: s.CPUs, AutoRemove: s.AutoRemove,
		StopSignal: s.StopSignal, StopTimeout: s.StopTimeout, ReadOnly: s.ReadOnly, DNS: s.DNS}
	if s.ImageID != "" {
		ds.Image, ds.Labels = s.ImageID, maps.Clone(s.Labels)
		if ds.Labels == nil {
			ds.Labels = map[string]string{}
		}
		ds.Labels[LabelImage] = s.Image // the daemon would only show the id
	}
	for _, t := range s.Tmpfs {
		if ds.Tmpfs == nil {
			ds.Tmpfs = map[string]int64{}
		}
		mb := t.SizeMB
		if mb <= 0 {
			mb = TmpfsDefaultMB
		}
		ds.Tmpfs[t.Target] = mb
	}
	for name, addr := range s.Hosts {
		ds.ExtraHosts = append(ds.ExtraHosts, name+":"+addr)
	}
	sort.Strings(ds.ExtraHosts)
	switch s.Network {
	case NetworkNone, "":
		ds.NetworkNone = len(s.Ports) == 0
	case NetworkHost:
		ds.Network = "host"
	default:
		ds.Network, ds.Aliases = s.Network, append([]string{s.Hostname}, s.Aliases...)
	}
	for _, p := range s.Ports {
		ip := p.HostIP
		if ip == "" {
			ip = "127.0.0.1"
		}
		ds.Ports = append(ds.Ports, docker.Port{HostIP: ip, HostPort: p.Host, ContainerPort: p.Container})
	}
	for _, m := range s.Mounts {
		ds.Mounts = append(ds.Mounts, docker.Mount{Source: m.Source, Target: m.Target, ReadOnly: m.ReadOnly})
	}
	return ds
}

// ensureNetwork creates a named network on the daemon the first time.
func (d Docker) ensureNetwork(ctx context.Context, s Spec) error {
	if s.Network == "" || s.Network == NetworkNone || s.Network == NetworkHost {
		return nil
	}
	_, err := d.C.EnsureNetwork(ctx, s.Network, map[string]string{LabelManaged: "true"}, false)
	return err
}

func (d Docker) Run(ctx context.Context, s Spec) (Info, error) {
	if len(s.Helpers) > 0 {
		return Info{}, ErrNoHelpers
	}
	if s.ImageID == "" {
		if err := d.EnsureImage(ctx, s.Image, Auth{}, false, nil); err != nil {
			return Info{}, err
		}
	}
	if err := d.ensureNetwork(ctx, s); err != nil {
		return Info{}, err
	}
	id, err := d.C.CreateContainer(ctx, d.spec(s))
	if err != nil {
		return Info{}, err
	}
	if len(s.Files) > 0 {
		if err := d.C.CopyFilesMode(ctx, id, "/", s.Files, s.FileModes); err != nil {
			_ = d.C.RemoveContainer(ctx, id, true, true)
			return Info{}, err
		}
	}
	if err := d.C.StartContainer(ctx, id); err != nil {
		_ = d.C.RemoveContainer(ctx, id, true, true)
		return Info{}, err
	}
	return d.Inspect(ctx, id)
}

func (d Docker) RunOnce(ctx context.Context, s Spec) (Result, error) {
	if len(s.Helpers) > 0 {
		return Result{}, ErrNoHelpers
	}
	if err := d.EnsureImage(ctx, s.Image, Auth{}, false, nil); err != nil {
		return Result{}, err
	}
	if err := d.ensureNetwork(ctx, s); err != nil {
		return Result{}, err
	}
	res, err := d.C.RunOnce(ctx, d.spec(s), s.Files)
	return Result{Stdout: res.Stdout, Stderr: res.Stderr, ExitCode: res.ExitCode}, err
}

func (d Docker) Start(ctx context.Context, id string) error { return wrap(d.C.StartContainer(ctx, id)) }

func (d Docker) Stop(ctx context.Context, id string, timeout time.Duration) error {
	return wrap(d.C.StopContainer(ctx, id, timeout))
}

func (d Docker) Remove(ctx context.Context, id string, force bool) error {
	return wrap(d.C.RemoveContainer(ctx, id, force, true))
}

func (d Docker) Inspect(ctx context.Context, id string) (Info, error) {
	c, err := d.C.InspectContainer(ctx, id)
	if err != nil {
		return Info{}, wrap(err)
	}
	info := Info{ID: c.ID, Name: c.Name, Image: cmp.Or(c.Labels[LabelImage], c.Image), ImageID: c.ImageID, State: c.State, ExitCode: c.ExitCode,
		Labels: c.Labels, Engine: "docker", Limited: true}
	if t, err := time.Parse(time.RFC3339Nano, c.Started); err == nil && !t.IsZero() && t.Year() > 1 {
		info.StartedAt = &t
	}
	if len(c.Networks) > 0 {
		info.Network = c.Networks[0]
	}
	return info, nil
}

func (d Docker) List(ctx context.Context, labels map[string]string, all bool) ([]Info, error) {
	list, err := d.C.ListContainers(ctx, all, labels)
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(list))
	for _, c := range list {
		i := Info{ID: c.ID, Name: c.Name, Image: cmp.Or(c.Labels[LabelImage], c.Image), State: c.State, Labels: c.Labels, CreatedAt: c.Created, Engine: "docker", Limited: true}
		for _, p := range c.Ports {
			i.Ports = append(i.Ports, Port{HostIP: p.HostIP, Host: p.HostPort, Container: p.ContainerPort})
		}
		out = append(out, i)
	}
	return out, nil
}

func (d Docker) Logs(ctx context.Context, id string, tail int) ([]LogLine, error) {
	so, se, err := d.C.Logs(ctx, id, tail, time.Time{})
	if err != nil {
		return nil, wrap(err)
	}
	var out []LogLine
	for stream, text := range map[string]string{"stdout": so, "stderr": se} {
		for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
			if l != "" {
				out = append(out, LogLine{Stream: stream, Text: l})
			}
		}
	}
	return out, nil
}

func (d Docker) Wait(ctx context.Context, id string) (int, error) {
	code, err := d.C.WaitContainer(ctx, id)
	return code, wrap(err)
}

func wrap(err error) error {
	if errors.Is(err, docker.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

func (d Docker) Images(ctx context.Context) ([]ImageInfo, error) {
	list, err := d.C.ListImages(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ImageInfo, 0, len(list))
	for _, i := range list {
		out = append(out, ImageInfo{ID: i.ID, Tags: i.Tags, SizeMB: i.SizeMB, Created: i.Created})
	}
	return out, nil
}

func (d Docker) RemoveImage(ctx context.Context, name string) error {
	return wrap(d.C.RemoveImage(ctx, name, false))
}

func (d Docker) Dial(ctx context.Context, id string, port int) (net.Conn, error) {
	c, err := d.C.InspectContainer(ctx, id)
	if err != nil {
		return nil, wrap(err)
	}
	host := c.IP
	if host == "" {
		host = "127.0.0.1" // host network
	}
	var dl net.Dialer
	return dl.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
}

// Volumes lists the daemon's volumes; Docker does not report their size here.
func (d Docker) Volumes(ctx context.Context) ([]VolumeInfo, error) {
	list, err := d.C.ListVolumes(ctx, nil)
	if err != nil {
		return nil, err
	}
	out := make([]VolumeInfo, len(list))
	for i, v := range list {
		out[i] = VolumeInfo{Name: v.Name, SizeMB: -1}
	}
	return out, nil
}

// RemoveVolume deletes a volume; the daemon refuses while a container uses it.
func (d Docker) RemoveVolume(ctx context.Context, name string) error {
	err := d.C.RemoveVolume(ctx, name, false)
	if errors.Is(err, docker.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

// Exec runs a command in a running container (no stdin through Docker).
func (d Docker) Exec(ctx context.Context, id string, e ExecSpec) (int, error) {
	if e.TTY {
		return -1, fmt.Errorf("a terminal in a container needs capivaraflow's built-in engine")
	}
	if e.Stdin != nil {
		return -1, fmt.Errorf("sending input to a command needs capivaraflow's built-in engine")
	}
	res, err := d.C.Exec(ctx, id, e.Cmd, e.WorkDir, e.User, e.Env)
	if err != nil {
		return -1, wrap(err)
	}
	if e.Stdout != nil {
		_, _ = io.WriteString(e.Stdout, res.Stdout)
	}
	if e.Stderr != nil {
		_, _ = io.WriteString(e.Stderr, res.Stderr)
	}
	return res.ExitCode, nil
}

// dockerUsage keeps the previous CPU readings of Docker containers (the
// engine value is copied around, so the samples live here).
var dockerUsage usageSampler

// Usage measures running containers with the daemon's one-shot stats.
// Limits are not reported: Docker gives the host's memory when there is none.
func (d Docker) Usage(ctx context.Context, ids []string) ([]Usage, error) {
	names := map[string]string{}
	var measured []string
	for _, id := range ids {
		info, err := d.Inspect(ctx, id)
		if err == nil && info.Running() {
			names[info.ID] = info.Name
			measured = append(measured, info.ID)
		}
	}
	return dockerUsage.measure(ctx, measured, names, func(id string) (rawUsage, bool) {
		st, err := d.C.ContainerStats(ctx, id)
		if err != nil {
			return rawUsage{}, false
		}
		return rawUsage{cpuUsec: st.CPUNanos / 1000, memory: st.Memory}, true
	}), nil
}

var _ Controller = Docker{}

func (d Docker) Signal(ctx context.Context, id, sig string) error {
	s, err := signals.Parse(sig)
	if err != nil {
		return err
	}
	return wrap(d.C.KillContainer(ctx, id, signals.Name(s)))
}

func (d Docker) Pause(ctx context.Context, id string) error { return wrap(d.C.PauseContainer(ctx, id)) }

func (d Docker) Resume(ctx context.Context, id string) error {
	return wrap(d.C.UnpauseContainer(ctx, id))
}

func (d Docker) SetLimits(ctx context.Context, id string, memoryMB int64, cpus float64) error {
	return wrap(d.C.UpdateLimits(ctx, id, memoryMB, cpus))
}

// ImagePorts are the TCP ports an image declares, when Docker has it.
func (d Docker) ImagePorts(ctx context.Context, image string, _ Auth) ([]int, error) {
	declared, err := d.C.ImagePorts(ctx, image)
	return oci.TCPPorts(declared), err
}
