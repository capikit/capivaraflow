package native

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/docker"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// Docker nodes manage containers on the host through the Docker daemon.
// Every operation is idempotent where it can be ("ensure" semantics): run a
// workflow twice and the second run reports changed=false. That keeps
// automations deterministic and safe to re-run.

const labelSpec = "io.capivaraflow.spec" // hash of the spec a container was created from

func dockerOps(param string, ops ...nodes.Option) nodes.ParamSpec {
	return nodes.ParamSpec{Name: param, Label: "Operation", Type: nodes.TOptions, Default: ops[0].Value, NoExpr: true, Options: ops}
}

func showOps(ops ...string) map[string][]string { return map[string][]string{"operation": ops} }

func dockerContainer() nodes.Node {
	return define(nodes.Descriptor{
		Type: "docker.container", DisplayName: "Docker host: container", Product: "Docker host", Brand: "docker", Category: "infra", Icon: "box", Risk: nodes.RiskDestructive, Credentials: []string{"dockerHost"}, CredentialOptional: true,
		Description: "Runs and manages containers on another machine's Docker (a Docker host connection), apart from capivaraflow's own infrastructure: run (create or update), start, stop, restart, remove, logs, list.",
		RiskBy: &nodes.RiskBy{Param: "operation", Values: map[string]nodes.Risk{
			"list": nodes.RiskRead, "get": nodes.RiskRead, "logs": nodes.RiskRead,
			"run": nodes.RiskWrite, "start": nodes.RiskWrite, "stop": nodes.RiskWrite, "restart": nodes.RiskWrite,
			"remove": nodes.RiskDestructive}},
		Params: []nodes.ParamSpec{
			dockerOps("operation",
				nodes.Option{Value: "run", Label: "Run (create or update)"}, nodes.Option{Value: "start", Label: "Start"},
				nodes.Option{Value: "stop", Label: "Stop"}, nodes.Option{Value: "restart", Label: "Restart"},
				nodes.Option{Value: "remove", Label: "Remove"}, nodes.Option{Value: "logs", Label: "Read logs"},
				nodes.Option{Value: "get", Label: "Get details"}, nodes.Option{Value: "list", Label: "List"}),
			{Name: "name", Label: "Container name", Type: nodes.TString, Placeholder: "web", ShowIf: showOps("run", "start", "stop", "restart", "remove", "logs", "get"),
				Description: "Name or id. For Run it identifies the container, so running again updates it instead of creating another."},
			{Name: "image", Label: "Image", Type: nodes.TString, Placeholder: "nginx:1.27", ShowIf: showOps("run")},
			{Name: "command", Label: "Command", Type: nodes.TString, Placeholder: "npm start", ShowIf: showOps("run"),
				Description: "Optional. Overrides the image's command; quotes group arguments."},
			{Name: "ports", Label: "Published ports", Type: nodes.TCollection, ShowIf: showOps("run"), Fields: []nodes.ParamSpec{
				{Name: "host", Label: "Host port", Type: nodes.TNumber}, {Name: "container", Label: "Container port", Type: nodes.TNumber},
				{Name: "protocol", Label: "Protocol", Type: nodes.TOptions, Default: "tcp", Options: []nodes.Option{{Value: "tcp", Label: "TCP"}, {Value: "udp", Label: "UDP"}}},
				{Name: "bind", Label: "Listen on", Type: nodes.TString, Placeholder: "127.0.0.1", Description: "Empty = all interfaces."}}},
			{Name: "env", Label: "Environment variables", Type: nodes.TKeyValue, ShowIf: showOps("run")},
			{Name: "volumes", Label: "Volumes", Type: nodes.TCollection, ShowIf: showOps("run"), Fields: []nodes.ParamSpec{
				{Name: "source", Label: "Volume or host path", Type: nodes.TString, Placeholder: "app-data or /srv/app"},
				{Name: "target", Label: "Path in the container", Type: nodes.TString, Placeholder: "/data"},
				{Name: "readOnly", Label: "Read only", Type: nodes.TBoolean}}},
			{Name: "network", Label: "Network", Type: nodes.TString, Placeholder: "app-net", ShowIf: showOps("run"),
				Description: "Containers on the same network reach each other by container name."},
			{Name: "restart", Advanced: true, Label: "Restart policy", Type: nodes.TOptions, Default: "unless-stopped", NoExpr: true, ShowIf: showOps("run"), Options: []nodes.Option{
				{Value: "unless-stopped", Label: "Always, unless stopped by hand"}, {Value: "always", Label: "Always"},
				{Value: "on-failure", Label: "Only when it fails"}, {Value: "no", Label: "Never"}}},
			{Name: "pull", Advanced: true, Label: "Download the image", Type: nodes.TOptions, Default: "missing", NoExpr: true, ShowIf: showOps("run"), Options: []nodes.Option{
				{Value: "missing", Label: "When missing"}, {Value: "always", Label: "Always (get updates)"}, {Value: "never", Label: "Never"}}},
			{Name: "memoryMb", Advanced: true, Label: "Memory limit (MB)", Type: nodes.TNumber, ShowIf: showOps("run")},
			{Name: "cpus", Advanced: true, Label: "CPU limit", Type: nodes.TNumber, Placeholder: "1.5", ShowIf: showOps("run")},
			{Name: "labels", Advanced: true, Label: "Labels", Type: nodes.TKeyValue, ShowIf: showOps("run")},
			{Name: "tail", Advanced: true, Label: "Last lines", Type: nodes.TNumber, Default: 100, ShowIf: showOps("logs")},
			{Name: "scope", Advanced: true, Label: "Show", Type: nodes.TOptions, Default: "capivaraflow", NoExpr: true, ShowIf: showOps("list"), Options: []nodes.Option{
				{Value: "capivaraflow", Label: "Containers created by capivaraflow"}, {Value: "all", Label: "All containers on the server"}}},
			{Name: "includeStopped", Advanced: true, Label: "Include stopped", Type: nodes.TBoolean, Default: true, ShowIf: showOps("list")},
		},
		AgentHints: `Uses the step's Docker host connection (credential type dockerHost), or the local socket without one. "run" is idempotent: it creates the container, or recreates it only when image/command/ports/env/volumes/network/limits changed, otherwise just ensures it is running. ` +
			`Output for run/start/stop/restart/remove: {"name","id","image","state","changed","action"} with action created|recreated|started|unchanged|stopped|restarted|removed|absent. ` +
			`list: one item per container {"name","id","image","state","status","ports","labels"}. logs: {"name","stdout","stderr"}. ` +
			`Example run params: {"operation":"run","name":"web","image":"nginx:1.27","ports":[{"host":8080,"container":80}],"network":"app-net"}. ` +
			`Create networks/volumes first with docker.network / docker.volume (operation ensure).`,
	}, func(c nodes.Context) (nodes.Result, error) {
		cli, err := c.Docker()
		if err != nil {
			return nil, err
		}
		op, _ := c.Raw("operation").(string)
		if op == "" {
			op = "run"
		}
		if op == "list" {
			labels := map[string]string{docker.LabelManaged: "true", docker.LabelWorkspace: c.WorkspaceID()}
			if s, _ := c.Raw("scope").(string); s == "all" {
				labels = nil
			}
			all, err := c.Bool("includeStopped", 0)
			if err != nil {
				return nil, err
			}
			list, err := cli.ListContainers(c.Ctx(), all, labels)
			if err != nil {
				return nil, err
			}
			out := make([]domain.Item, 0, len(list))
			for _, ct := range list {
				out = append(out, toItem(ct))
			}
			return nodes.Main(out), nil
		}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			name, err := c.String("name", i)
			if err != nil {
				return nil, err
			}
			if name = strings.TrimSpace(name); name == "" {
				return nil, errors.New("set the container name")
			}
			ctx := c.Ctx()
			switch op {
			case "run":
				return runContainer(c, cli, i, name)
			case "get":
				d, err := cli.InspectContainer(ctx, name)
				if err != nil {
					return nil, err
				}
				return []domain.Item{toItem(d)}, nil
			case "logs":
				tail := 100
				if v, err := c.Number("tail", i); err == nil && v > 0 {
					tail = int(v)
				}
				so, se, err := cli.Logs(ctx, name, tail, time.Time{})
				if err != nil {
					return nil, err
				}
				return []domain.Item{{"name": name, "stdout": so, "stderr": se}}, nil
			case "remove":
				err := cli.RemoveContainer(ctx, name, true, false)
				if errors.Is(err, docker.ErrNotFound) {
					return []domain.Item{{"name": name, "changed": false, "action": "absent"}}, nil
				}
				if err != nil {
					return nil, err
				}
				c.Audit("infra.container.removed", name, nil)
				return []domain.Item{{"name": name, "changed": true, "action": "removed"}}, nil
			case "start", "stop", "restart":
				before, err := cli.InspectContainer(ctx, name)
				if err != nil {
					return nil, err
				}
				action, changed := op+"ed", true
				switch op {
				case "start":
					action, changed = "started", !before.Running
					err = cli.StartContainer(ctx, name)
				case "stop":
					action, changed = "stopped", before.Running
					err = cli.StopContainer(ctx, name, 10*time.Second)
				default:
					err = cli.RestartContainer(ctx, name, 10*time.Second)
				}
				if err != nil {
					return nil, err
				}
				if !changed {
					action = "unchanged"
				} else {
					c.Audit("infra.container."+action, name, nil)
				}
				after, err := cli.InspectContainer(ctx, name)
				if err != nil {
					return nil, err
				}
				item := toItem(after)
				item["changed"], item["action"] = changed, action
				return []domain.Item{item}, nil
			}
			return nil, fmt.Errorf("unknown operation %q", op)
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func runContainer(c nodes.Context, cli *docker.Client, i int, name string) ([]domain.Item, error) {
	ctx := c.Ctx()
	spec := docker.ContainerSpec{Name: name}
	var err error
	if spec.Image, err = c.String("image", i); err != nil {
		return nil, err
	}
	if spec.Image = strings.TrimSpace(spec.Image); spec.Image == "" {
		return nil, errors.New("set the image, e.g. nginx:1.27")
	}
	cmd, err := c.String("command", i)
	if err != nil {
		return nil, err
	}
	if spec.Cmd, err = splitArgs(cmd); err != nil {
		return nil, err
	}
	if spec.Env, err = keyValues(c, "env", i); err != nil {
		return nil, err
	}
	extra, err := keyValues(c, "labels", i)
	if err != nil {
		return nil, err
	}
	rows, err := collection(c, "ports", i)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		cp := toInt(r["container"])
		if cp <= 0 {
			return nil, errors.New("each published port needs a container port")
		}
		p := docker.Port{ContainerPort: cp, HostPort: toInt(r["host"]), Protocol: str(r["protocol"]), HostIP: str(r["bind"])}
		spec.Ports = append(spec.Ports, p)
	}
	if rows, err = collection(c, "volumes", i); err != nil {
		return nil, err
	}
	for _, r := range rows {
		m := docker.Mount{Source: str(r["source"]), Target: str(r["target"]), ReadOnly: r["readOnly"] == true}
		if m.Source == "" || !strings.HasPrefix(m.Target, "/") {
			return nil, errors.New("each volume needs a source and an absolute path in the container")
		}
		spec.Mounts = append(spec.Mounts, m)
	}
	if spec.Network, err = c.String("network", i); err != nil {
		return nil, err
	}
	spec.Network = strings.TrimSpace(spec.Network)
	spec.RestartPolicy, _ = c.Raw("restart").(string)
	if spec.RestartPolicy == "" {
		spec.RestartPolicy = "unless-stopped"
	}
	if v, err := c.Number("memoryMb", i); err == nil && v > 0 {
		spec.MemoryMB = int64(v)
	}
	if v, err := c.Number("cpus", i); err == nil && v > 0 {
		spec.CPUs = v
	}

	// The hash covers everything that defines the container, so an unchanged
	// node leaves the running container alone.
	sum := sha256.Sum256([]byte(docker.MarshalSpec(spec)))
	hash := hex.EncodeToString(sum[:8])
	spec.Labels = map[string]string{}
	for k, v := range extra {
		spec.Labels[k] = v
	}
	spec.Labels[docker.LabelManaged] = "true"
	spec.Labels[docker.LabelWorkspace] = c.WorkspaceID()
	spec.Labels[docker.LabelWorkflow] = c.WorkflowID()
	spec.Labels[labelSpec] = hash

	pull, _ := c.Raw("pull").(string)
	pulled := false
	switch pull {
	case "always":
		if err := cli.PullImage(ctx, spec.Image, nil); err != nil {
			return nil, err
		}
		pulled = true
	case "never":
	default:
		ok, err := cli.ImageExists(ctx, spec.Image)
		if err != nil {
			return nil, err
		}
		if !ok {
			c.Log("downloading image %s", spec.Image)
			if err := cli.PullImage(ctx, spec.Image, nil); err != nil {
				return nil, err
			}
			pulled = true
		}
	}

	action := "created"
	existing, err := cli.InspectContainer(ctx, name)
	switch {
	case errors.Is(err, docker.ErrNotFound):
	case err != nil:
		return nil, err
	default:
		sameImage := true
		if pulled { // a newer image under the same tag means an update
			sameImage = imageID(ctx, cli, spec.Image) == existing.ImageID
		}
		if existing.Labels[labelSpec] == hash && sameImage {
			action = "unchanged"
			if !existing.Running {
				if err := cli.StartContainer(ctx, name); err != nil {
					return nil, err
				}
				action = "started"
			}
			d, err := cli.InspectContainer(ctx, name)
			if err != nil {
				return nil, err
			}
			item := toItem(d)
			item["changed"], item["action"] = action != "unchanged", action
			if action == "started" {
				c.Audit("infra.container.started", name, map[string]any{"image": spec.Image})
			}
			return []domain.Item{item}, nil
		}
		if existing.Labels[docker.LabelManaged] != "true" {
			return nil, fmt.Errorf("a container named %q exists but was not created by capivaraflow; remove or rename it first", name)
		}
		c.Log("container %s changed; recreating it", name)
		if err := cli.RemoveContainer(ctx, name, true, false); err != nil {
			return nil, err
		}
		action = "recreated"
	}
	if spec.Network != "" {
		if _, err := cli.EnsureNetwork(ctx, spec.Network, map[string]string{docker.LabelManaged: "true", docker.LabelWorkspace: c.WorkspaceID()}, false); err != nil {
			return nil, err
		}
	}
	id, err := cli.CreateContainer(ctx, spec)
	if err != nil {
		return nil, err
	}
	if err := cli.StartContainer(ctx, id); err != nil {
		return nil, err
	}
	d, err := cli.InspectContainer(ctx, id)
	if err != nil {
		return nil, err
	}
	item := toItem(d)
	item["changed"], item["action"] = true, action
	details := map[string]any{"image": spec.Image}
	if len(spec.Ports) > 0 {
		details["ports"] = spec.Ports
	}
	if spec.Network != "" {
		details["network"] = spec.Network
	}
	c.Audit("infra.container."+action, name, details)
	return []domain.Item{item}, nil
}

func imageID(ctx context.Context, cli *docker.Client, ref string) string {
	imgs, err := cli.ListImages(ctx)
	if err != nil {
		return ""
	}
	want := ref
	if !strings.Contains(ref[strings.LastIndex(ref, "/")+1:], ":") {
		want += ":latest"
	}
	for _, im := range imgs {
		for _, t := range im.Tags {
			if t == want {
				return im.ID
			}
		}
	}
	return ""
}

func dockerExec() nodes.Node {
	return define(nodes.Descriptor{
		Type: "docker.exec", DisplayName: "Docker host: command", Product: "Docker host", Brand: "docker", Category: "infra", Icon: "terminal", Risk: nodes.RiskDestructive, Credentials: []string{"dockerHost"}, CredentialOptional: true,
		Description: "Runs a command inside a running container of a Docker host and returns its output.",
		Params: []nodes.ParamSpec{
			{Name: "container", Label: "Container name", Type: nodes.TString, Required: true, Placeholder: "db"},
			{Name: "command", Label: "Command", Type: nodes.TCode, Language: "shell", Required: true, Placeholder: "pg_dump -U app app > /backup/app.sql"},
			{Name: "workdir", Advanced: true, Label: "Working directory", Type: nodes.TString},
			{Name: "user", Advanced: true, Label: "Run as user", Type: nodes.TString},
			{Name: "failOnError", Advanced: true, Label: "Fail on non-zero exit code", Type: nodes.TBoolean, Default: true, NoExpr: true},
		},
		AgentHints: `Runs through "sh -c" inside the container (the image must have sh). Output: {"container","stdout","stderr","exitCode"}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		cli, err := c.Docker()
		if err != nil {
			return nil, err
		}
		failOnErr, _ := c.Bool("failOnError", 0)
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			name, err := c.String("container", i)
			if err != nil {
				return nil, err
			}
			cmd, err := c.String("command", i)
			if err != nil {
				return nil, err
			}
			wd, _ := c.String("workdir", i)
			user, _ := c.String("user", i)
			res, err := cli.Exec(c.Ctx(), strings.TrimSpace(name), []string{"sh", "-c", cmd}, wd, user, nil)
			if err != nil {
				return nil, err
			}
			c.Audit("infra.container.exec", strings.TrimSpace(name), map[string]any{"command": truncate(cmd, 500), "exitCode": res.ExitCode})
			if failOnErr && res.ExitCode != 0 {
				return nil, fmt.Errorf("command exited with %d: %s", res.ExitCode, truncate(res.Stderr+res.Stdout, 400))
			}
			return []domain.Item{{"container": name, "stdout": res.Stdout, "stderr": res.Stderr, "exitCode": res.ExitCode}}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func dockerImage() nodes.Node {
	return define(nodes.Descriptor{
		Type: "docker.image", DisplayName: "Docker host: image", Product: "Docker host", Brand: "docker", Category: "infra", Icon: "layers", Risk: nodes.RiskDestructive,
		Description: "Downloads, lists or removes images on a Docker host.",
		Credentials: []string{"dockerHost", "dockerRegistry"}, CredentialOptional: true,
		RiskBy: &nodes.RiskBy{Param: "operation", Values: map[string]nodes.Risk{"list": nodes.RiskRead, "pull": nodes.RiskWrite, "remove": nodes.RiskDestructive}},
		Params: []nodes.ParamSpec{
			dockerOps("operation", nodes.Option{Value: "pull", Label: "Download"}, nodes.Option{Value: "list", Label: "List"}, nodes.Option{Value: "remove", Label: "Remove"}),
			{Name: "image", Label: "Image", Type: nodes.TString, Placeholder: "postgres:17", ShowIf: showOps("pull", "remove")},
		},
		AgentHints: `Private registries: select a dockerRegistry credential. pull output: {"image","pulled":true}. list: one item per image {"id","tags","sizeMb","created"}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		cli, err := c.Docker()
		if err != nil {
			return nil, err
		}
		op, _ := c.Raw("operation").(string)
		if op == "list" {
			imgs, err := cli.ListImages(c.Ctx())
			if err != nil {
				return nil, err
			}
			out := make([]domain.Item, 0, len(imgs))
			for _, im := range imgs {
				out = append(out, toItem(im))
			}
			return nodes.Main(out), nil
		}
		var auth map[string]string
		if _, cred, err := c.Credential(); err == nil && cred != nil {
			auth = map[string]string{"username": credString(cred, "username"), "password": credString(cred, "password"), "serveraddress": credString(cred, "server")}
		}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			ref, err := c.String("image", i)
			if err != nil {
				return nil, err
			}
			if ref = strings.TrimSpace(ref); ref == "" {
				return nil, errors.New("set the image, e.g. postgres:17")
			}
			if op == "remove" {
				err := cli.RemoveImage(c.Ctx(), ref, false)
				if errors.Is(err, docker.ErrNotFound) {
					return []domain.Item{{"image": ref, "changed": false}}, nil
				}
				if err == nil {
					c.Audit("infra.image.removed", ref, nil)
				}
				return []domain.Item{{"image": ref, "changed": err == nil}}, err
			}
			if err := cli.PullImage(c.Ctx(), ref, auth); err != nil {
				return nil, err
			}
			c.Audit("infra.image.pulled", ref, nil)
			return []domain.Item{{"image": ref, "pulled": true}}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func dockerNetwork() nodes.Node {
	return define(nodes.Descriptor{
		Type: "docker.network", DisplayName: "Docker host: network", Product: "Docker host", Brand: "docker", Category: "infra", Icon: "network", Risk: nodes.RiskDestructive, Credentials: []string{"dockerHost"}, CredentialOptional: true,
		Description: "Creates, lists or removes networks of a Docker host, and attaches its containers to them.",
		RiskBy: &nodes.RiskBy{Param: "operation", Values: map[string]nodes.Risk{"list": nodes.RiskRead, "ensure": nodes.RiskWrite,
			"connect": nodes.RiskWrite, "disconnect": nodes.RiskWrite, "remove": nodes.RiskDestructive}},
		Params: []nodes.ParamSpec{
			dockerOps("operation", nodes.Option{Value: "ensure", Label: "Create if missing"}, nodes.Option{Value: "connect", Label: "Connect a container"},
				nodes.Option{Value: "disconnect", Label: "Disconnect a container"}, nodes.Option{Value: "list", Label: "List"}, nodes.Option{Value: "remove", Label: "Remove"}),
			{Name: "name", Label: "Network name", Type: nodes.TString, Placeholder: "app-net", ShowIf: showOps("ensure", "connect", "disconnect", "remove")},
			{Name: "internal", Advanced: true, Label: "Internal only (no internet access)", Type: nodes.TBoolean, ShowIf: showOps("ensure")},
			{Name: "container", Label: "Container name", Type: nodes.TString, ShowIf: showOps("connect", "disconnect")},
			{Name: "alias", Advanced: true, Label: "Name on the network", Type: nodes.TString, ShowIf: showOps("connect"), Description: "Optional extra name other containers can use."},
		},
		AgentHints: `ensure output: {"name","changed"}. Containers on the same network reach each other by name.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		cli, err := c.Docker()
		if err != nil {
			return nil, err
		}
		op, _ := c.Raw("operation").(string)
		if op == "list" {
			list, err := cli.ListNetworks(c.Ctx(), nil)
			if err != nil {
				return nil, err
			}
			out := make([]domain.Item, 0, len(list))
			for _, n := range list {
				out = append(out, toItem(n))
			}
			return nodes.Main(out), nil
		}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			name, err := c.String("name", i)
			if err != nil {
				return nil, err
			}
			if name = strings.TrimSpace(name); name == "" {
				return nil, errors.New("set the network name")
			}
			ctx := c.Ctx()
			switch op {
			case "remove":
				err := cli.RemoveNetwork(ctx, name)
				if errors.Is(err, docker.ErrNotFound) {
					return []domain.Item{{"name": name, "changed": false}}, nil
				}
				if err == nil {
					c.Audit("infra.network.removed", name, nil)
				}
				return []domain.Item{{"name": name, "changed": err == nil}}, err
			case "connect", "disconnect":
				ct, err := c.String("container", i)
				if err != nil {
					return nil, err
				}
				if op == "connect" {
					alias, _ := c.String("alias", i)
					var aliases []string
					if alias = strings.TrimSpace(alias); alias != "" {
						aliases = []string{alias}
					}
					err = cli.ConnectNetwork(ctx, name, ct, aliases)
					if err != nil && strings.Contains(err.Error(), "already exists") {
						return []domain.Item{{"name": name, "container": ct, "changed": false}}, nil
					}
				} else {
					err = cli.DisconnectNetwork(ctx, name, ct)
				}
				return []domain.Item{{"name": name, "container": ct, "changed": err == nil}}, err
			default:
				internal, _ := c.Bool("internal", i)
				created, err := cli.EnsureNetwork(ctx, name, map[string]string{docker.LabelManaged: "true", docker.LabelWorkspace: c.WorkspaceID()}, internal)
				if created {
					c.Audit("infra.network.created", name, map[string]any{"internal": internal})
				}
				return []domain.Item{{"name": name, "changed": created}}, err
			}
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func dockerVolume() nodes.Node {
	return define(nodes.Descriptor{
		Type: "docker.volume", DisplayName: "Docker host: volume", Product: "Docker host", Brand: "docker", Category: "infra", Icon: "hard-drive", Risk: nodes.RiskDestructive, Credentials: []string{"dockerHost"}, CredentialOptional: true,
		Description: "Creates, lists or removes volumes of a Docker host: storage that survives when its containers are recreated.",
		RiskBy:      &nodes.RiskBy{Param: "operation", Values: map[string]nodes.Risk{"list": nodes.RiskRead, "ensure": nodes.RiskWrite, "remove": nodes.RiskDestructive}},
		Params: []nodes.ParamSpec{
			dockerOps("operation", nodes.Option{Value: "ensure", Label: "Create if missing"}, nodes.Option{Value: "list", Label: "List"}, nodes.Option{Value: "remove", Label: "Remove (deletes its data)"}),
			{Name: "name", Label: "Volume name", Type: nodes.TString, Placeholder: "db-data", ShowIf: showOps("ensure", "remove")},
		},
		AgentHints: `Use a volume for any data that must survive a container update (databases, uploads). ensure output: {"name","changed"}. remove deletes the data: destructive.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		cli, err := c.Docker()
		if err != nil {
			return nil, err
		}
		op, _ := c.Raw("operation").(string)
		if op == "list" {
			list, err := cli.ListVolumes(c.Ctx(), nil)
			if err != nil {
				return nil, err
			}
			out := make([]domain.Item, 0, len(list))
			for _, v := range list {
				out = append(out, toItem(v))
			}
			return nodes.Main(out), nil
		}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			name, err := c.String("name", i)
			if err != nil {
				return nil, err
			}
			if name = strings.TrimSpace(name); name == "" {
				return nil, errors.New("set the volume name")
			}
			if op == "remove" {
				err := cli.RemoveVolume(c.Ctx(), name, false)
				if errors.Is(err, docker.ErrNotFound) {
					return []domain.Item{{"name": name, "changed": false}}, nil
				}
				if err == nil {
					c.Audit("infra.volume.removed", name, nil)
				}
				return []domain.Item{{"name": name, "changed": err == nil}}, err
			}
			created, err := cli.EnsureVolume(c.Ctx(), name, map[string]string{docker.LabelManaged: "true", docker.LabelWorkspace: c.WorkspaceID()})
			if created {
				c.Audit("infra.volume.created", name, nil)
			}
			return []domain.Item{{"name": name, "changed": created}}, err
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

// --- helpers ----------------------------------------------------------------

// toItem turns a struct into an item through its JSON form.
func toItem(v any) domain.Item {
	b, _ := json.Marshal(v)
	var m domain.Item
	_ = json.Unmarshal(b, &m)
	return m
}

func keyValues(c nodes.Context, name string, i int) (map[string]string, error) {
	rows, err := collection(c, name, i)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		k := strings.TrimSpace(str(r["name"]))
		if k != "" {
			out[k] = str(r["value"])
		}
	}
	return out, nil
}

func collection(c nodes.Context, name string, i int) ([]map[string]any, error) {
	v, err := c.Param(name, i)
	if err != nil || v == nil {
		return nil, err
	}
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a list", name)
	}
	out := make([]map[string]any, 0, len(list))
	for _, x := range list {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func toInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	}
	return 0
}

// splitArgs splits a command line like a shell would for quoting only:
// `sh -c "echo hi"` -> [sh -c echo hi]. No variables or globbing.
func splitArgs(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inArg := false
	var quote rune
	escaped := false
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, inArg = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, inArg = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if inArg {
				out = append(out, cur.String())
				cur.Reset()
				inArg = false
			}
		default:
			cur.WriteRune(r)
			inArg = true
		}
	}
	if quote != 0 {
		return nil, errors.New("the command has an unclosed quote")
	}
	if inArg {
		out = append(out, cur.String())
	}
	return out, nil
}
