package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Port publishes a container port on the host.
type Port struct {
	HostIP        string `json:"hostIp,omitempty"`
	HostPort      int    `json:"hostPort"`
	ContainerPort int    `json:"containerPort"`
	Protocol      string `json:"protocol,omitempty"` // tcp (default) | udp
}

// Mount attaches a volume or host path.
type Mount struct {
	Source   string `json:"source"` // volume name or absolute host path
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

// ContainerSpec is what capivaraflow can ask for when creating a container.
type ContainerSpec struct {
	Name          string            `json:"name"`
	Image         string            `json:"image"`
	Cmd           []string          `json:"cmd,omitempty"`
	Entrypoint    []string          `json:"entrypoint,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	Labels        map[string]string `json:"labels,omitempty"`
	Ports         []Port            `json:"ports,omitempty"`
	Mounts        []Mount           `json:"mounts,omitempty"`
	Network       string            `json:"network,omitempty"`
	Aliases       []string          `json:"aliases,omitempty"`
	RestartPolicy string            `json:"restart,omitempty"` // no | always | unless-stopped | on-failure
	WorkingDir    string            `json:"workdir,omitempty"`
	User          string            `json:"user,omitempty"`
	MemoryMB      int64             `json:"memoryMb,omitempty"`
	CPUs          float64           `json:"cpus,omitempty"`
	StopSignal    string            `json:"stopSignal,omitempty"`
	StopTimeout   int               `json:"stopTimeout,omitempty"` // seconds; 0 leaves the daemon's default
	AutoRemove    bool              `json:"-"`
	NetworkNone   bool              `json:"-"`
	// ReadOnly root filesystem, Tmpfs (target: size in MB), DNS servers and
	// ExtraHosts ("name:address").
	ReadOnly   bool             `json:"readOnly,omitempty"`
	Tmpfs      map[string]int64 `json:"tmpfs,omitempty"`
	DNS        []string         `json:"dns,omitempty"`
	ExtraHosts []string         `json:"extraHosts,omitempty"`
}

// Container is the summary of a container.
type Container struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Image   string            `json:"image"`
	State   string            `json:"state"`  // created | running | exited | paused | restarting | dead
	Status  string            `json:"status"` // human readable, e.g. "Up 3 minutes"
	Ports   []Port            `json:"ports"`
	Labels  map[string]string `json:"labels"`
	Created time.Time         `json:"created"`
}

type apiContainer struct {
	ID      string            `json:"Id"`
	Names   []string          `json:"Names"`
	Image   string            `json:"Image"`
	State   string            `json:"State"`
	Status  string            `json:"Status"`
	Created int64             `json:"Created"`
	Labels  map[string]string `json:"Labels"`
	Ports   []struct {
		IP          string `json:"IP"`
		PrivatePort int    `json:"PrivatePort"`
		PublicPort  int    `json:"PublicPort"`
		Type        string `json:"Type"`
	} `json:"Ports"`
}

// ListContainers lists containers; all includes stopped ones. labels filters
// by label (empty value = label present).
func (c *Client) ListContainers(ctx context.Context, all bool, labels map[string]string) ([]Container, error) {
	q := filters(labels, nil)
	if all {
		q.Set("all", "1")
	}
	var raw []apiContainer
	if err := c.json(ctx, http.MethodGet, "/containers/json", q, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]Container, 0, len(raw))
	for _, r := range raw {
		ct := Container{ID: r.ID, Image: r.Image, State: r.State, Status: r.Status, Labels: r.Labels,
			Created: time.Unix(r.Created, 0).UTC(), Ports: []Port{}}
		if len(r.Names) > 0 {
			ct.Name = strings.TrimPrefix(r.Names[0], "/")
		}
		if ct.Labels == nil {
			ct.Labels = map[string]string{}
		}
		seen := map[string]bool{}
		for _, p := range r.Ports {
			if p.PublicPort == 0 {
				continue
			}
			key := fmt.Sprintf("%d/%d/%s", p.PublicPort, p.PrivatePort, p.Type)
			if seen[key] { // IPv4 and IPv6 bindings are listed twice
				continue
			}
			seen[key] = true
			ct.Ports = append(ct.Ports, Port{HostIP: p.IP, HostPort: p.PublicPort, ContainerPort: p.PrivatePort, Protocol: p.Type})
		}
		out = append(out, ct)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ContainerDetails is the useful part of an inspect.
type ContainerDetails struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Image    string            `json:"image"`   // as requested (e.g. nginx:1.27)
	ImageID  string            `json:"imageId"` // sha256:...
	State    string            `json:"state"`
	Running  bool              `json:"running"`
	ExitCode int               `json:"exitCode"`
	Health   string            `json:"health,omitempty"`
	Started  string            `json:"startedAt"`
	Env      []string          `json:"env"`
	Labels   map[string]string `json:"labels"`
	Networks []string          `json:"networks"`
	IP       string            `json:"ip,omitempty"`
	Restart  string            `json:"restart"`
}

// InspectContainer returns details of a container by id or name.
func (c *Client) InspectContainer(ctx context.Context, id string) (ContainerDetails, error) {
	var r struct {
		ID     string `json:"Id"`
		Name   string `json:"Name"`
		Image  string `json:"Image"`
		Config struct {
			Image  string            `json:"Image"`
			Env    []string          `json:"Env"`
			Labels map[string]string `json:"Labels"`
		} `json:"Config"`
		State struct {
			Status    string `json:"Status"`
			Running   bool   `json:"Running"`
			ExitCode  int    `json:"ExitCode"`
			StartedAt string `json:"StartedAt"`
			Health    *struct {
				Status string `json:"Status"`
			} `json:"Health"`
		} `json:"State"`
		HostConfig struct {
			RestartPolicy struct {
				Name string `json:"Name"`
			} `json:"RestartPolicy"`
		} `json:"HostConfig"`
		NetworkSettings struct {
			Networks map[string]struct {
				IPAddress string `json:"IPAddress"`
			} `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if err := c.json(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/json", nil, nil, &r); err != nil {
		return ContainerDetails{}, err
	}
	d := ContainerDetails{ID: r.ID, Name: strings.TrimPrefix(r.Name, "/"), Image: r.Config.Image, ImageID: r.Image,
		State: r.State.Status, Running: r.State.Running, ExitCode: r.State.ExitCode, Started: r.State.StartedAt,
		Env: r.Config.Env, Labels: r.Config.Labels, Restart: r.HostConfig.RestartPolicy.Name, Networks: []string{}}
	if r.State.Health != nil {
		d.Health = r.State.Health.Status
	}
	for name, n := range r.NetworkSettings.Networks {
		d.Networks = append(d.Networks, name)
		if d.IP == "" {
			d.IP = n.IPAddress
		}
	}
	sort.Strings(d.Networks)
	if d.Labels == nil {
		d.Labels = map[string]string{}
	}
	return d, nil
}

// CreateContainer creates (but does not start) a container and returns its id.
func (c *Client) CreateContainer(ctx context.Context, s ContainerSpec) (string, error) {
	env := make([]string, 0, len(s.Env))
	for k, v := range s.Env {
		env = append(env, k+"="+v)
	}
	sort.Strings(env)
	exposed := map[string]struct{}{}
	bindings := map[string][]map[string]string{}
	for _, p := range s.Ports {
		proto := p.Protocol
		if proto == "" {
			proto = "tcp"
		}
		key := strconv.Itoa(p.ContainerPort) + "/" + proto
		exposed[key] = struct{}{}
		if p.HostPort > 0 {
			bindings[key] = append(bindings[key], map[string]string{"HostIp": p.HostIP, "HostPort": strconv.Itoa(p.HostPort)})
		}
	}
	var mounts []map[string]any
	for _, m := range s.Mounts {
		typ := "volume"
		if strings.HasPrefix(m.Source, "/") {
			typ = "bind"
		}
		mounts = append(mounts, map[string]any{"Type": typ, "Source": m.Source, "Target": m.Target, "ReadOnly": m.ReadOnly})
	}
	host := map[string]any{"PortBindings": bindings, "Mounts": mounts, "AutoRemove": s.AutoRemove}
	if s.RestartPolicy != "" && s.RestartPolicy != "no" {
		host["RestartPolicy"] = map[string]any{"Name": s.RestartPolicy}
	}
	if s.MemoryMB > 0 {
		host["Memory"] = s.MemoryMB << 20
	}
	if s.CPUs > 0 {
		host["NanoCpus"] = int64(s.CPUs * 1e9)
	}
	if s.ReadOnly {
		host["ReadonlyRootfs"] = true
	}
	if len(s.Tmpfs) > 0 {
		t := map[string]string{}
		for target, mb := range s.Tmpfs {
			t[target] = "size=" + strconv.FormatInt(mb, 10) + "m"
		}
		host["Tmpfs"] = t
	}
	if len(s.DNS) > 0 {
		host["Dns"] = s.DNS
	}
	if len(s.ExtraHosts) > 0 {
		host["ExtraHosts"] = s.ExtraHosts
	}
	body := map[string]any{
		"Image": s.Image, "Env": env, "Labels": s.Labels, "ExposedPorts": exposed, "HostConfig": host,
		"WorkingDir": s.WorkingDir, "User": s.User,
	}
	if len(s.Cmd) > 0 {
		body["Cmd"] = s.Cmd
	}
	if len(s.Entrypoint) > 0 {
		body["Entrypoint"] = s.Entrypoint
	}
	if s.StopSignal != "" {
		body["StopSignal"] = s.StopSignal
	}
	if s.StopTimeout > 0 {
		body["StopTimeout"] = s.StopTimeout
	}
	switch {
	case s.NetworkNone:
		host["NetworkMode"] = "none"
	case s.Network != "":
		host["NetworkMode"] = s.Network
		ep := map[string]any{}
		if len(s.Aliases) > 0 {
			ep["Aliases"] = s.Aliases
		}
		body["NetworkingConfig"] = map[string]any{"EndpointsConfig": map[string]any{s.Network: ep}}
	}
	q := url.Values{}
	if s.Name != "" {
		q.Set("name", s.Name)
	}
	var out struct {
		ID string `json:"Id"`
	}
	if err := c.json(ctx, http.MethodPost, "/containers/create", q, body, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// StartContainer starts a container; starting a running one is not an error.
func (c *Client) StartContainer(ctx context.Context, id string) error {
	err := c.json(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/start", nil, nil, nil)
	if isStatus(err, http.StatusNotModified) {
		return nil
	}
	return err
}

// StopContainer stops a container, killing it after timeout. A negative
// timeout leaves it to the container's own (its StopTimeout, else the
// daemon's default).
func (c *Client) StopContainer(ctx context.Context, id string, timeout time.Duration) error {
	q := url.Values{}
	if timeout >= 0 {
		q.Set("t", strconv.Itoa(int(timeout.Seconds())))
	}
	err := c.json(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/stop", q, nil, nil)
	if isStatus(err, http.StatusNotModified) {
		return nil
	}
	return err
}

// RestartContainer restarts a container.
func (c *Client) RestartContainer(ctx context.Context, id string, timeout time.Duration) error {
	q := url.Values{"t": {strconv.Itoa(int(timeout.Seconds()))}}
	return c.json(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/restart", q, nil, nil)
}

// RemoveContainer removes a container (force stops it first).
func (c *Client) RemoveContainer(ctx context.Context, id string, force, volumes bool) error {
	q := url.Values{}
	if force {
		q.Set("force", "1")
	}
	if volumes {
		q.Set("v", "1")
	}
	return c.json(ctx, http.MethodDelete, "/containers/"+url.PathEscape(id), q, nil, nil)
}

// WaitContainer blocks until the container stops and returns its exit code.
func (c *Client) WaitContainer(ctx context.Context, id string) (int, error) {
	var out struct {
		StatusCode int `json:"StatusCode"`
		Error      *struct {
			Message string `json:"Message"`
		} `json:"Error"`
	}
	if err := c.json(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/wait", nil, nil, &out); err != nil {
		return -1, err
	}
	if out.Error != nil && out.Error.Message != "" {
		return out.StatusCode, errors.New(out.Error.Message)
	}
	return out.StatusCode, nil
}

// Logs returns the last tail lines (0 = all) of stdout and stderr.
func (c *Client) Logs(ctx context.Context, id string, tail int, since time.Time) (string, string, error) {
	q := url.Values{"stdout": {"1"}, "stderr": {"1"}}
	if tail > 0 {
		q.Set("tail", strconv.Itoa(tail))
	}
	if !since.IsZero() {
		q.Set("since", strconv.FormatInt(since.Unix(), 10))
	}
	res, err := c.do(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/logs", q, nil)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	var so, se bytes.Buffer
	if strings.Contains(res.Header.Get("Content-Type"), "multiplexed") || !c.isTTY(ctx, id) {
		err = demux(res.Body, &so, &se, 5<<20)
	} else {
		_, err = io.Copy(&so, io.LimitReader(res.Body, 5<<20))
	}
	return so.String(), se.String(), err
}

func (c *Client) isTTY(ctx context.Context, id string) bool {
	var r struct {
		Config struct {
			Tty bool `json:"Tty"`
		} `json:"Config"`
	}
	_ = c.json(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/json", nil, nil, &r)
	return r.Config.Tty
}

// ExecResult is the outcome of a command run inside a container.
type ExecResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exitCode"`
}

// Exec runs cmd inside a running container and waits for it.
func (c *Client) Exec(ctx context.Context, id string, cmd []string, workdir, user string, env map[string]string) (ExecResult, error) {
	var envs []string
	for k, v := range env {
		envs = append(envs, k+"="+v)
	}
	body := map[string]any{"Cmd": cmd, "AttachStdout": true, "AttachStderr": true, "WorkingDir": workdir, "User": user, "Env": envs}
	var created struct {
		ID string `json:"Id"`
	}
	if err := c.json(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/exec", nil, body, &created); err != nil {
		return ExecResult{}, err
	}
	res, err := c.do(ctx, http.MethodPost, "/exec/"+created.ID+"/start", nil, map[string]any{"Detach": false, "Tty": false})
	if err != nil {
		return ExecResult{}, err
	}
	var so, se bytes.Buffer
	err = demux(res.Body, &so, &se, 5<<20)
	res.Body.Close()
	if err != nil {
		return ExecResult{}, err
	}
	var info struct {
		ExitCode int `json:"ExitCode"`
	}
	if err := c.json(ctx, http.MethodGet, "/exec/"+created.ID+"/json", nil, nil, &info); err != nil {
		return ExecResult{}, err
	}
	return ExecResult{Stdout: so.String(), Stderr: se.String(), ExitCode: info.ExitCode}, nil
}

// RunOnce runs a short-lived container: creates it, copies files into it,
// starts it, waits for it to exit, collects its output and removes it. It is
// used for jobs and for Code blocks in languages that run in runtime images.
// Files are copied through the API, so this also works with a remote daemon.
func (c *Client) RunOnce(ctx context.Context, s ContainerSpec, files map[string][]byte) (ExecResult, error) {
	id, err := c.CreateContainer(ctx, s)
	if err != nil {
		return ExecResult{}, err
	}
	defer func() {
		rmCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = c.RemoveContainer(rmCtx, id, true, true)
	}()
	if len(files) > 0 {
		if err := c.CopyFiles(ctx, id, "/", files); err != nil {
			return ExecResult{}, err
		}
	}
	if err := c.StartContainer(ctx, id); err != nil {
		return ExecResult{}, err
	}
	code, err := c.WaitContainer(ctx, id)
	if err != nil {
		return ExecResult{}, err
	}
	logCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	so, se, err := c.Logs(logCtx, id, 0, time.Time{})
	if err != nil {
		return ExecResult{}, err
	}
	return ExecResult{Stdout: so, Stderr: se, ExitCode: code}, nil
}

// CopyFiles writes files (paths relative to dir) into a container.
func (c *Client) CopyFiles(ctx context.Context, id, dir string, files map[string][]byte) error {
	return c.CopyFilesMode(ctx, id, dir, files, nil)
}

// CopyFilesMode is CopyFiles with permissions per file (default 0644).
func (c *Client) CopyFilesMode(ctx context.Context, id, dir string, files map[string][]byte, modes map[string]uint32) error {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		mode := int64(0o644)
		if m, ok := modes[n]; ok {
			mode = int64(m)
		}
		if err := tw.WriteHeader(&tar.Header{Name: strings.TrimPrefix(n, "/"), Mode: mode, Size: int64(len(files[n])), ModTime: time.Now()}); err != nil {
			return err
		}
		if _, err := tw.Write(files[n]); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	q := url.Values{"path": {dir}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.base+"/containers/"+url.PathEscape(id)+"/archive?"+q.Encode(), &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-tar")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return &APIError{Status: res.StatusCode, Message: strings.TrimSpace(string(raw))}
	}
	return nil
}

func isStatus(err error, status int) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == status
}

// MarshalSpec is a helper for logs and tests.
func MarshalSpec(s ContainerSpec) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Stats is one reading of a container's counters.
type Stats struct {
	// CPUNanos is the CPU time used since the container started.
	CPUNanos uint64
	// Memory is the memory in use minus the inactive file cache.
	Memory int64
}

// ContainerStats takes one reading of a running container (one-shot: no
// second sample, so it answers at once).
func (c *Client) ContainerStats(ctx context.Context, id string) (Stats, error) {
	var r struct {
		CPU struct {
			Usage struct {
				Total uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
		} `json:"cpu_stats"`
		Memory struct {
			Usage uint64            `json:"usage"`
			Stats map[string]uint64 `json:"stats"`
		} `json:"memory_stats"`
	}
	q := url.Values{"stream": {"false"}, "one-shot": {"true"}}
	if err := c.json(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/stats", q, nil, &r); err != nil {
		return Stats{}, err
	}
	inactive := r.Memory.Stats["inactive_file"]             // cgroup v2
	if v, ok := r.Memory.Stats["total_inactive_file"]; ok { // cgroup v1
		inactive = v
	}
	mem := int64(r.Memory.Usage)
	if inactive < r.Memory.Usage {
		mem -= int64(inactive)
	}
	return Stats{CPUNanos: r.CPU.Usage.Total, Memory: mem}, nil
}

// KillContainer sends a signal ("SIGHUP") to a container.
func (c *Client) KillContainer(ctx context.Context, id, signal string) error {
	q := url.Values{}
	q.Set("signal", signal)
	return c.json(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/kill", q, nil, nil)
}

// PauseContainer freezes a container; UnpauseContainer thaws it.
func (c *Client) PauseContainer(ctx context.Context, id string) error {
	return c.json(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/pause", nil, nil, nil)
}

func (c *Client) UnpauseContainer(ctx context.Context, id string) error {
	return c.json(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/unpause", nil, nil, nil)
}

// UpdateLimits changes a running container's memory (MB) and CPUs; 0
// removes a limit.
func (c *Client) UpdateLimits(ctx context.Context, id string, memoryMB int64, cpus float64) error {
	body := map[string]any{"Memory": memoryMB << 20, "MemorySwap": -1, "NanoCpus": int64(cpus * 1e9)}
	if memoryMB > 0 {
		body["MemorySwap"] = memoryMB << 20
	}
	return c.json(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/update", nil, body, nil)
}
