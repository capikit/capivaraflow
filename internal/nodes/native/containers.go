package native

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/oci"
)

// Container nodes manage capivaraflow's own containers: the built-in engine runs
// them without Docker (or Docker does, when the server is set up so). Like
// the Docker nodes they are idempotent and report changed/action.

func ctrContainer() nodes.Node {
	return define(nodes.Descriptor{
		Type: "container.manage", DisplayName: "Container", Category: "infra", Icon: "box", Risk: nodes.RiskDestructive,
		Description: "Runs and manages capivaraflow's own containers on this server, no Docker needed: run (create or update), start, stop, restart, remove, logs, list.",
		Check:       true,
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
			{Name: "network", Label: "Network", Type: nodes.TOptions, Default: "private", NoExpr: true, ShowIf: showOps("run"), Options: []nodes.Option{
				{Value: "private", Label: "Private (with internet)"}, {Value: "isolated", Label: "Isolated (no network)"}, {Value: "host", Label: "Server network (shares its ports)"}}},
			{Name: "ports", Label: "Published ports", Type: nodes.TCollection, ShowIf: showOps("run"), Fields: []nodes.ParamSpec{
				{Name: "host", Label: "Server port", Type: nodes.TNumber}, {Name: "container", Label: "Container port", Type: nodes.TNumber},
				{Name: "bind", Label: "Listen on", Type: nodes.TString, Placeholder: "127.0.0.1", Description: "0.0.0.0 makes it reachable from other machines."}}},
			{Name: "env", Label: "Environment variables", Type: nodes.TKeyValue, ShowIf: showOps("run")},
			{Name: "volumes", Label: "Volumes", Type: nodes.TCollection, ShowIf: showOps("run"), Fields: []nodes.ParamSpec{
				{Name: "source", Label: "Volume name or server path", Type: nodes.TString, Placeholder: "app-data or /srv/app"},
				{Name: "target", Label: "Path in the container", Type: nodes.TString, Placeholder: "/data"},
				{Name: "readOnly", Label: "Read only", Type: nodes.TBoolean}}},
			{Name: "pull", Advanced: true, Label: "Download the image", Type: nodes.TOptions, Default: "missing", NoExpr: true, ShowIf: showOps("run"), Options: []nodes.Option{
				{Value: "missing", Label: "When missing"}, {Value: "always", Label: "Always (get updates)"}}},
			{Name: "memoryMb", Advanced: true, Label: "Memory limit (MB)", Type: nodes.TNumber, ShowIf: showOps("run")},
			{Name: "cpus", Advanced: true, Label: "CPU limit", Type: nodes.TNumber, Placeholder: "1.5", ShowIf: showOps("run")},
			{Name: "labels", Advanced: true, Label: "Labels", Type: nodes.TKeyValue, ShowIf: showOps("run")},
			{Name: "tail", Advanced: true, Label: "Last lines", Type: nodes.TNumber, Default: 100, ShowIf: showOps("logs")},
			{Name: "includeStopped", Advanced: true, Label: "Include stopped", Type: nodes.TBoolean, Default: true, ShowIf: showOps("list")},
		},
		Credentials: []string{"dockerRegistry"}, CredentialOptional: true,
		AgentHints: `capivaraflow's own containers (built-in engine, no Docker needed). "run" is idempotent: it creates the container, or recreates it only when image/command/ports/env/volumes/network/limits changed, otherwise just ensures it runs. ` +
			`network "private" (default): the workspace's network, with internet access, where the containers and jobs of the workspace are reached by name; published ports are forwarded by capivaraflow; "isolated": no network at all; "host": shares the server's network (listens on server ports directly). ` +
			`Volumes: a plain name is a persistent volume kept by capivaraflow; an absolute path binds a server directory, and network "host" is the server's own: both only in the system workspace (administrators), since they reach the server itself. ` +
			`Output for run/start/stop/restart/remove: {"name","id","image","state","changed","action"} with action created|recreated|started|unchanged|stopped|restarted|removed|absent. ` +
			`list: one item per container. logs: {"name","stdout","stderr","lines"}. ` +
			`Example: {"operation":"run","name":"web","image":"nginx:1.27-alpine","ports":[{"host":8080,"container":80}]}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		eng, err := c.Containers()
		if err != nil {
			return nil, err
		}
		op, _ := c.Raw("operation").(string)
		if op == "" {
			op = "run"
		}
		mine := map[string]string{container.LabelManaged: "true", container.LabelWorkspace: c.WorkspaceID()}
		if op == "list" {
			all, err := c.Bool("includeStopped", 0)
			if err != nil {
				return nil, err
			}
			list, err := eng.List(c.Ctx(), mine, all)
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
			if op == "run" {
				return runOwnContainer(c, eng, i, name)
			}
			info, err := eng.Inspect(ctx, name)
			if errors.Is(err, container.ErrNotFound) && (op == "remove" || op == "stop") {
				return []domain.Item{{"name": name, "changed": false, "action": "absent"}}, nil
			}
			if err != nil {
				return nil, err
			}
			if op != "get" && op != "logs" && info.Labels[container.LabelWorkspace] != c.WorkspaceID() {
				return nil, fmt.Errorf("container %s does not belong to this workspace", name)
			}
			if c.Check() {
				// Say what would happen, touch nothing.
				plan := func(action string, changed bool) ([]domain.Item, error) {
					return []domain.Item{{"name": name, "id": info.ID, "image": info.Image, "state": info.State, "changed": changed, "action": action}}, nil
				}
				switch op {
				case "start":
					return plan(map[bool]string{true: "unchanged", false: "started"}[info.Running()], !info.Running())
				case "stop":
					return plan(map[bool]string{true: "stopped", false: "unchanged"}[info.Running()], info.Running())
				case "restart":
					return plan("restarted", true)
				case "remove":
					return plan("removed", true)
				}
			}
			result := func(action string, changed bool) []domain.Item {
				if changed {
					c.Audit("infra.container."+action, name, map[string]any{"image": info.Image, "engine": eng.Name()})
				}
				now, _ := eng.Inspect(ctx, info.ID)
				return []domain.Item{{"name": name, "id": info.ID, "image": info.Image, "state": now.State, "changed": changed, "action": action}}
			}
			switch op {
			case "get":
				return []domain.Item{toItem(info)}, nil
			case "logs":
				tail := 100
				if v, err := c.Number("tail", i); err == nil && v > 0 {
					tail = int(v)
				}
				lines, err := eng.Logs(ctx, info.ID, tail)
				if err != nil {
					return nil, err
				}
				so, se := container.SplitLogs(lines)
				return []domain.Item{{"name": name, "stdout": so, "stderr": se, "lines": toItem(map[string]any{"v": lines})["v"]}}, nil
			case "start":
				if info.Running() {
					return result("unchanged", false), nil
				}
				return result("started", true), eng.Start(ctx, info.ID)
			case "stop":
				if !info.Running() {
					return result("unchanged", false), nil
				}
				if err := eng.Stop(ctx, info.ID, 10*time.Second); err != nil {
					return nil, err
				}
				return result("stopped", true), nil
			case "restart":
				if err := eng.Stop(ctx, info.ID, 10*time.Second); err != nil {
					return nil, err
				}
				if err := eng.Start(ctx, info.ID); err != nil {
					return nil, err
				}
				return result("restarted", true), nil
			case "remove":
				if err := eng.Remove(ctx, info.ID, true); err != nil {
					return nil, err
				}
				c.Audit("infra.container.removed", name, map[string]any{"image": info.Image, "engine": eng.Name()})
				return []domain.Item{{"name": name, "id": info.ID, "changed": true, "action": "removed"}}, nil
			}
			return nil, fmt.Errorf("unknown operation %q", op)
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

// runOwnContainer creates, recreates or keeps a container so it matches the
// node's parameters.
func runOwnContainer(c nodes.Context, eng container.Engine, i int, name string) ([]domain.Item, error) {
	ctx := c.Ctx()
	s := container.Spec{Name: name, Network: container.NetworkNone}
	var err error
	if s.Image, err = c.String("image", i); err != nil {
		return nil, err
	}
	if s.Image = strings.TrimSpace(s.Image); s.Image == "" {
		return nil, errors.New("set the image, e.g. nginx:1.27-alpine")
	}
	cmd, err := c.String("command", i)
	if err != nil {
		return nil, err
	}
	if s.Cmd, err = splitArgs(cmd); err != nil {
		return nil, err
	}
	if net, _ := c.Raw("network").(string); net != "" {
		s.Network = container.NetworkFor(net, c.WorkspaceID())
	} else {
		s.Network = container.NetworkFor("private", c.WorkspaceID())
	}
	if s.Env, err = keyValues(c, "env", i); err != nil {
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
		p := container.Port{Container: toInt(r["container"]), Host: toInt(r["host"]), HostIP: str(r["bind"])}
		if p.Container <= 0 || p.Host <= 0 {
			return nil, errors.New("each published port needs a server port and a container port")
		}
		s.Ports = append(s.Ports, p)
	}
	if rows, err = collection(c, "volumes", i); err != nil {
		return nil, err
	}
	var volumes []string
	for _, r := range rows {
		m := container.Mount{Source: str(r["source"]), Target: str(r["target"]), ReadOnly: r["readOnly"] == true}
		if m.Source == "" || !strings.HasPrefix(m.Target, "/") {
			return nil, errors.New("each volume needs a source and an absolute path in the container")
		}
		s.Mounts = append(s.Mounts, m)
		if !strings.HasPrefix(m.Source, "/") {
			volumes = append(volumes, m.Source)
		}
	}
	// A volume is the workspace's: the engine knows it by a name that
	// another workspace's volume of the same name never has.
	if len(volumes) > 0 {
		refs, err := c.Volumes(volumes)
		if err != nil {
			return nil, err
		}
		for i := range s.Mounts {
			if ref, ok := refs[s.Mounts[i].Source]; ok {
				s.Mounts[i].Source = ref
			}
		}
	}
	if v, err := c.Number("memoryMb", i); err == nil && v > 0 {
		s.MemoryMB = int64(v)
	}
	if v, err := c.Number("cpus", i); err == nil && v > 0 {
		s.CPUs = v
	}
	raw, _ := json.Marshal(s)
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:8])
	s.Labels = map[string]string{}
	for k, v := range extra {
		s.Labels[k] = v
	}
	s.Labels[container.LabelManaged] = "true"
	s.Labels[container.LabelWorkspace] = c.WorkspaceID()
	if err := s.HostAccess(); err != nil {
		return nil, err
	}
	s.Labels[container.LabelWorkflow] = c.WorkflowID()
	s.Labels[container.LabelSpec] = hash

	auth := container.Auth{Scope: c.WorkspaceID()}
	if _, cred, err := c.Credential(); err != nil {
		return nil, err
	} else if cred != nil {
		auth.Username, auth.Password = str(cred["username"]), str(cred["password"])
	}
	pull, _ := c.Raw("pull").(string)
	if c.Check() {
		return planOwnContainer(c, eng, s, hash, pull == "always")
	}
	if err := eng.EnsureImage(ctx, s.Image, auth, pull == "always", func(f string, a ...any) { c.Log(f, a...) }); err != nil {
		return nil, err
	}
	imgID := ownImageID(c, eng, s.Image)

	action := "created"
	if cur, err := eng.Inspect(ctx, name); err == nil {
		if cur.Labels[container.LabelManaged] != "true" {
			return nil, fmt.Errorf("a container named %q exists but was not created by capivaraflow; pick another name", name)
		}
		if cur.Labels[container.LabelWorkspace] != c.WorkspaceID() {
			return nil, fmt.Errorf("container %q belongs to another workspace", name)
		}
		if cur.Labels[container.LabelSpec] == hash && (imgID == "" || cur.ImageID == "" || sameID(cur.ImageID, imgID)) {
			item := toItem(cur)
			if cur.Running() {
				item["changed"], item["action"] = false, "unchanged"
				return []domain.Item{item}, nil
			}
			if err := eng.Start(ctx, cur.ID); err != nil {
				return nil, err
			}
			c.Audit("infra.container.started", name, map[string]any{"image": s.Image, "engine": eng.Name()})
			now, _ := eng.Inspect(ctx, cur.ID)
			item = toItem(now)
			item["changed"], item["action"] = true, "started"
			return []domain.Item{item}, nil
		}
		if err := eng.Remove(ctx, cur.ID, true); err != nil {
			return nil, err
		}
		action = "recreated"
	} else if !errors.Is(err, container.ErrNotFound) {
		return nil, err
	}
	info, err := eng.Run(ctx, s)
	if err != nil {
		return nil, err
	}
	details := map[string]any{"image": s.Image, "engine": eng.Name(), "network": s.Network}
	if len(s.Ports) > 0 {
		details["ports"] = s.Ports
	}
	c.Audit("infra.container."+action, name, details)
	if info.Note != "" {
		c.Log("%s", info.Note)
	}
	item := toItem(info)
	item["changed"], item["action"] = true, action
	return []domain.Item{item}, nil
}

// planOwnContainer is runOwnContainer in a check run: it compares what is
// asked with what exists and downloads nothing, so an image that would be
// downloaded again (pull "always") counts as a possible change of image.
func planOwnContainer(c nodes.Context, eng container.Engine, s container.Spec, hash string, pullAlways bool) ([]domain.Item, error) {
	item := domain.Item{"name": s.Name, "image": s.Image, "changed": true, "action": "created"}
	cur, err := eng.Inspect(c.Ctx(), s.Name)
	switch {
	case errors.Is(err, container.ErrNotFound):
	case err != nil:
		return nil, err
	case cur.Labels[container.LabelManaged] != "true":
		return nil, fmt.Errorf("a container named %q exists but was not created by capivaraflow; pick another name", s.Name)
	case cur.Labels[container.LabelWorkspace] != c.WorkspaceID():
		return nil, fmt.Errorf("container %q belongs to another workspace", s.Name)
	default:
		item = toItem(cur)
		imgID := ownImageID(c, eng, s.Image)
		switch {
		case cur.Labels[container.LabelSpec] != hash || (imgID != "" && cur.ImageID != "" && !sameID(cur.ImageID, imgID)):
			item["changed"], item["action"] = true, "recreated"
		case !cur.Running():
			item["changed"], item["action"] = true, "started"
		default:
			item["changed"], item["action"] = false, "unchanged"
			if pullAlways {
				item["detail"] = "recreated if the image has a newer version"
			}
		}
	}
	if item["changed"] == true && ownImageID(c, eng, s.Image) == "" {
		item["detail"] = "the image is downloaded first"
	}
	return []domain.Item{item}, nil
}

func ctrImage() nodes.Node {
	return define(nodes.Descriptor{
		Type: "container.image", DisplayName: "Container image", Category: "infra", Icon: "layers", Risk: nodes.RiskDestructive,
		Description: "Downloads, lists and removes the images capivaraflow's containers run from.",
		Check:       true,
		RiskBy: &nodes.RiskBy{Param: "operation", Values: map[string]nodes.Risk{
			"list": nodes.RiskRead, "pull": nodes.RiskWrite, "remove": nodes.RiskDestructive}},
		Params: []nodes.ParamSpec{
			dockerOps("operation", nodes.Option{Value: "pull", Label: "Download"}, nodes.Option{Value: "list", Label: "List"}, nodes.Option{Value: "remove", Label: "Remove"}),
			{Name: "image", Label: "Image", Type: nodes.TString, Placeholder: "python:3.13-alpine", ShowIf: showOps("pull", "remove")},
		},
		Credentials: []string{"dockerRegistry"}, CredentialOptional: true,
		AgentHints: `pull: {"image","changed"} (downloads updates). list: one item per image {"id","tags","sizeMb","created"}. remove fails while a container uses the image.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		eng, err := c.Containers()
		if err != nil {
			return nil, err
		}
		op, _ := c.Raw("operation").(string)
		if op == "list" {
			list, err := eng.Images(c.Ctx())
			if err != nil {
				return nil, err
			}
			list = container.VisibleImages(eng, list, c.WorkspaceID())
			out := make([]domain.Item, 0, len(list))
			for _, img := range list {
				out = append(out, toItem(img))
			}
			return nodes.Main(out), nil
		}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			ref, err := c.String("image", i)
			if err != nil {
				return nil, err
			}
			if ref = strings.TrimSpace(ref); ref == "" {
				return nil, errors.New("set the image")
			}
			if op == "remove" {
				if !container.ImageAllowed(eng, ref, c.WorkspaceID()) {
					return nil, fmt.Errorf("image %s is not this workspace's to remove", ref)
				}
				if c.Check() {
					here := ownImageID(c, eng, ref) != ""
					return []domain.Item{{"image": ref, "changed": here, "action": map[bool]string{true: "removed", false: "absent"}[here]}}, nil
				}
				err := eng.RemoveImage(c.Ctx(), ref)
				if errors.Is(err, container.ErrNotFound) {
					return []domain.Item{{"image": ref, "changed": false}}, nil
				}
				if err != nil {
					return nil, err
				}
				c.Audit("infra.image.removed", ref, map[string]any{"engine": eng.Name()})
				return []domain.Item{{"image": ref, "changed": true}}, nil
			}
			auth := container.Auth{Scope: c.WorkspaceID()}
			if _, cred, err := c.Credential(); err != nil {
				return nil, err
			} else if cred != nil {
				auth.Username, auth.Password = str(cred["username"]), str(cred["password"])
			}
			if c.Check() {
				item := domain.Item{"image": ref, "changed": true, "action": "downloaded"}
				if ownImageID(c, eng, ref) != "" {
					item["detail"] = "only if the registry has a newer version"
				}
				return []domain.Item{item}, nil
			}
			if err := eng.EnsureImage(c.Ctx(), ref, auth, true, func(f string, a ...any) { c.Log(f, a...) }); err != nil {
				return nil, err
			}
			c.Audit("infra.image.pulled", ref, map[string]any{"engine": eng.Name()})
			return []domain.Item{{"image": ref, "changed": true}}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

// ownImageID finds the local id of an image name ("" when unknown), so a
// pulled update recreates the container even when its spec is unchanged.
func ownImageID(c nodes.Context, eng container.Engine, image string) string {
	ref, err := oci.ParseReference(image)
	if err != nil {
		return ""
	}
	want := ref.Short()
	list, err := eng.Images(c.Ctx())
	if err != nil {
		return ""
	}
	for _, img := range list {
		for _, t := range img.Tags {
			if t == want {
				return img.ID
			}
		}
	}
	return ""
}

func sameID(a, b string) bool {
	return strings.TrimPrefix(a, "sha256:") == strings.TrimPrefix(b, "sha256:")
}
