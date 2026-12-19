package native

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// The Service node declares long-running services. capivaraflow then keeps them
// running on its own (restarts, rolling updates, load-balanced ports), with
// no workflow needed after "apply": a workflow describes, the orchestrator
// maintains.
func serviceNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "service.manage", DisplayName: "Service", Category: "infra", Icon: "server", Risk: nodes.RiskDestructive,
		Description: "Keeps an application running on this server: N copies of an image on a stable port, restarted when they fail and updated without downtime.",
		Check:       true,
		RiskBy: &nodes.RiskBy{Param: "operation", Values: map[string]nodes.Risk{
			"get": nodes.RiskRead, "list": nodes.RiskRead, "logs": nodes.RiskRead,
			"apply": nodes.RiskWrite, "restart": nodes.RiskWrite, "stop": nodes.RiskWrite, "start": nodes.RiskWrite,
			"remove": nodes.RiskDestructive}},
		Params: []nodes.ParamSpec{
			dockerOps("operation",
				nodes.Option{Value: "apply", Label: "Apply (create or update)"}, nodes.Option{Value: "restart", Label: "Restart (no downtime)"},
				nodes.Option{Value: "stop", Label: "Stop"}, nodes.Option{Value: "start", Label: "Start"},
				nodes.Option{Value: "remove", Label: "Remove"}, nodes.Option{Value: "logs", Label: "Read logs"},
				nodes.Option{Value: "get", Label: "Get status"}, nodes.Option{Value: "list", Label: "List"}),
			{Name: "name", Label: "Service name", Type: nodes.TString, Placeholder: "web", ShowIf: showOps("apply", "restart", "stop", "start", "remove", "logs", "get"),
				Description: "Lowercase letters, digits and dashes. Applying the same name again updates the service."},
			{Name: "image", Label: "Image", Type: nodes.TString, Placeholder: "nginx:1.27-alpine", ShowIf: showOps("apply")},
			{Name: "command", Label: "Command", Type: nodes.TString, Placeholder: "npm start", ShowIf: showOps("apply"),
				Description: "Optional. Overrides the image's command."},
			{Name: "replicas", Label: "Copies (replicas)", Type: nodes.TNumber, Default: 1, ShowIf: showOps("apply"),
				Description: "How many copies run at the same time. Connections to the service ports are spread across them."},
			{Name: "ports", Label: "Ports", Type: nodes.TCollection, ShowIf: showOps("apply"), Fields: []nodes.ParamSpec{
				{Name: "port", Label: "Server port", Type: nodes.TNumber}, {Name: "target", Label: "Container port", Type: nodes.TNumber},
				{Name: "public", Label: "Reachable from other machines", Type: nodes.TBoolean}}},
			{Name: "env", Label: "Environment variables", Type: nodes.TKeyValue, ShowIf: showOps("apply")},
			{Name: "volumes", Label: "Volumes", Type: nodes.TCollection, ShowIf: showOps("apply"), Fields: []nodes.ParamSpec{
				{Name: "source", Label: "Volume name or server path", Type: nodes.TString, Placeholder: "app-data or /srv/app"},
				{Name: "target", Label: "Path in the container", Type: nodes.TString, Placeholder: "/data"},
				{Name: "readOnly", Label: "Read only", Type: nodes.TBoolean}}},
			{Name: "network", Label: "Network", Type: nodes.TOptions, Default: "private", NoExpr: true, ShowIf: showOps("apply"), Options: []nodes.Option{
				{Value: "private", Label: "Private (with internet)"}, {Value: "isolated", Label: "Isolated (no network)"}, {Value: "host", Label: "Server network (shares its ports)"}}},
			{Name: "restart", Label: "When a copy stops", Type: nodes.TOptions, Default: "always", NoExpr: true, ShowIf: showOps("apply"), Options: []nodes.Option{
				{Value: "always", Label: "Always start it again"}, {Value: "on-failure", Label: "Start it again only if it failed"}, {Value: "never", Label: "Leave it stopped"}}},
			{Name: "memoryMb", Label: "Memory limit per copy (MB)", Type: nodes.TNumber, ShowIf: showOps("apply")},
			{Name: "cpus", Label: "CPU limit per copy", Type: nodes.TNumber, Placeholder: "0.5", ShowIf: showOps("apply")},
			{Name: "wait", Label: "Wait until it is ready", Type: nodes.TBoolean, Default: true, ShowIf: showOps("apply", "restart", "start")},
			{Name: "tail", Label: "Last lines", Type: nodes.TNumber, Default: 100, ShowIf: showOps("logs")},
			{Name: "once", Label: "Once for the whole step", Type: nodes.TBoolean, Default: false, NoExpr: true, ShowIf: showOps("apply", "restart", "stop", "start", "remove", "logs", "get"),
				Description: "Off: the operation runs once per input item (8 items, 8 starts). On: it runs once, with the first item's values, and gives one item."},
		},
		AgentHints: `Declares a long-running service that capivaraflow keeps alive by itself (restarts failed copies, rolling updates with no downtime, balances connections on the service ports). ` +
			`Use it for anything that must stay up (web apps, APIs, databases); use container.manage for one-off containers. ` +
			`"apply" is idempotent: same params = {"changed":false}. It runs once per input item; set "once": true to run it once for the step (first item's values). Output: {"name","image","replicas","ready","updating","endpoints":[{"address","target"}],"changed","action"}. ` +
			`Ports: {"port": server port, "target": container port, "public": false = only this server (127.0.0.1)}. network "private" (default) is the workspace's network: internet access, and other applications reach it by its name; "isolated" has no network; "host" shares the server's network and runs one copy when it publishes ports. ` +
			`Example: {"operation":"apply","name":"web","image":"nginx:1.27-alpine","replicas":2,"ports":[{"port":8080,"target":80}]}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		svcs, err := c.Services()
		if err != nil {
			return nil, err
		}
		op, _ := c.Raw("operation").(string)
		if op == "" {
			op = "apply"
		}
		ws := c.WorkspaceID()
		if op == "list" {
			list, err := svcs.List(c.Ctx(), ws, "")
			if err != nil {
				return nil, err
			}
			out := make([]domain.Item, 0, len(list))
			for _, s := range list {
				out = append(out, serviceItem(s, svcs.Status(s)))
			}
			return nodes.Main(out), nil
		}
		in := c.Input()
		if once, _ := c.Bool("once", 0); once && len(in) > 1 {
			in = in[:1]
		}
		out, err := perItemOf(c, in, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			name, err := c.String("name", i)
			if err != nil {
				return nil, err
			}
			if name = strings.ToLower(strings.TrimSpace(name)); name == "" {
				return nil, errors.New("set the service name")
			}
			// Revisions this step makes say they came from its workflow.
			ctx := domain.WithRevisionInfo(c.Ctx(), domain.RevisionInfo{Source: domain.RevisionWorkflow, Actor: c.WorkflowID()})
			wait, _ := c.Bool("wait", i)
			check := c.Check()
			ready := func(s domain.Service, action string, changed bool) ([]domain.Item, error) {
				st := svcs.Status(s)
				if wait && changed && !check {
					wctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
					defer cancel()
					if st, err = svcs.WaitReady(wctx, s); err != nil {
						return nil, err
					}
				}
				item := serviceItem(s, st)
				item["changed"], item["action"] = changed, action
				return []domain.Item{item}, nil
			}
			switch op {
			case "apply":
				s, err := serviceFromParams(c, i, name)
				if err != nil {
					return nil, err
				}
				cur, getErr := svcs.Get(ctx, ws, name)
				if getErr == nil {
					// The block has no fields for these: keep what the
					// application was given elsewhere (form, file, CLI).
					s.Stopped, s.SecretEnv, s.Files, s.Registry = cur.Stopped, cur.SecretEnv, cur.Files, cur.Registry
					s.Health, s.Lifecycle, s.RolloutPolicy = cur.Health, cur.Lifecycle, cur.RolloutPolicy
				}
				if check {
					// The comparison Apply makes, without saving.
					if err := s.Normalize(); err != nil {
						return nil, err
					}
					if getErr != nil {
						item := domain.Item{"name": name, "image": s.Image, "replicas": s.Replicas, "changed": true, "action": "created"}
						return []domain.Item{item}, nil
					}
					s.ID, s.CreatedAt, s.CreatedBy, s.RestartedAt = cur.ID, cur.CreatedAt, cur.CreatedBy, cur.RestartedAt
					if s.ProjectID == "" {
						s.ProjectID = cur.ProjectID
					}
					if cur.SameDesired(s) {
						return ready(cur, "unchanged", false)
					}
					return ready(cur, "updated", true)
				}
				saved, changed, err := svcs.Apply(ctx, s)
				if err != nil {
					return nil, err
				}
				action := "unchanged"
				if changed {
					action = "updated"
					if errors.Is(getErr, domain.ErrNotFound) {
						action = "created"
					}
					c.Audit("infra.service."+action, name, map[string]any{"image": saved.Image, "replicas": saved.Replicas})
				}
				return ready(saved, action, changed)
			case "remove":
				if check {
					_, err := svcs.Get(ctx, ws, name)
					here := err == nil
					return []domain.Item{{"name": name, "changed": here, "action": map[bool]string{true: "removed", false: "absent"}[here]}}, nil
				}
				gone, err := svcs.Remove(ctx, ws, name)
				if err != nil {
					return nil, err
				}
				if gone {
					c.Audit("infra.service.removed", name, nil)
					return []domain.Item{{"name": name, "changed": true, "action": "removed"}}, nil
				}
				return []domain.Item{{"name": name, "changed": false, "action": "absent"}}, nil
			}
			s, err := svcs.Get(ctx, ws, name)
			if err != nil {
				if errors.Is(err, domain.ErrNotFound) {
					return nil, fmt.Errorf("service %q does not exist; apply it first", name)
				}
				return nil, err
			}
			switch op {
			case "get":
				return []domain.Item{serviceItem(s, svcs.Status(s))}, nil
			case "logs":
				tail := 100
				if v, err := c.Number("tail", i); err == nil && v > 0 {
					tail = int(v)
				}
				lines, err := svcs.Logs(ctx, s, tail)
				if err != nil {
					return nil, err
				}
				text := make([]string, len(lines))
				for k, l := range lines {
					text[k] = l.Text
				}
				return []domain.Item{{"name": name, "logs": strings.Join(text, "\n"), "lines": len(lines)}}, nil
			case "restart":
				if check {
					return ready(s, "restarted", true)
				}
				s, err := svcs.Restart(ctx, ws, name)
				if err != nil {
					return nil, err
				}
				c.Audit("infra.service.restarted", name, nil)
				return ready(s, "restarted", true)
			case "stop", "start":
				stop := op == "stop"
				if s.Stopped == stop {
					return ready(s, "unchanged", false)
				}
				if check {
					return ready(s, map[bool]string{true: "stopped", false: "started"}[stop], true)
				}
				s.Stopped = stop
				saved, _, err := svcs.Apply(ctx, s)
				if err != nil {
					return nil, err
				}
				action := map[bool]string{true: "stopped", false: "started"}[stop]
				c.Audit("infra.service."+action, name, nil)
				return ready(saved, action, true)
			}
			return nil, fmt.Errorf("unknown operation %q", op)
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func serviceFromParams(c nodes.Context, i int, name string) (domain.Service, error) {
	s := domain.Service{WorkspaceID: c.WorkspaceID(), ProjectID: c.ProjectID(), WorkflowID: c.WorkflowID(), Name: name, Replicas: 1}
	var err error
	if s.Image, err = c.String("image", i); err != nil {
		return s, err
	}
	cmd, err := c.String("command", i)
	if err != nil {
		return s, err
	}
	if s.Command, err = splitArgs(cmd); err != nil {
		return s, err
	}
	if v, err := c.Number("replicas", i); err == nil {
		s.Replicas = int(v)
	}
	rows, err := collection(c, "ports", i)
	if err != nil {
		return s, err
	}
	for _, r := range rows {
		s.Ports = append(s.Ports, domain.ServicePort{Port: toInt(r["port"]), Target: toInt(r["target"]), Public: r["public"] == true})
	}
	if s.Env, err = keyValues(c, "env", i); err != nil {
		return s, err
	}
	if len(s.Env) == 0 {
		s.Env = nil
	}
	if rows, err = collection(c, "volumes", i); err != nil {
		return s, err
	}
	var names []string
	for _, r := range rows {
		v := domain.ServiceVolume{Source: str(r["source"]), Target: str(r["target"]), ReadOnly: r["readOnly"] == true}
		s.Volumes = append(s.Volumes, v)
		if v.Source != "" && !strings.HasPrefix(v.Source, "/") {
			names = append(names, v.Source)
		}
	}
	// Volumes by name are the workspace's (made when missing).
	if len(names) > 0 {
		refs, err := c.Volumes(names)
		if err != nil {
			return s, err
		}
		for k := range s.Volumes {
			if ref, ok := refs[s.Volumes[k].Source]; ok {
				s.Volumes[k].Source = ref
			}
		}
	}
	s.Network, _ = c.Raw("network").(string)
	s.Restart, _ = c.Raw("restart").(string)
	if v, err := c.Number("memoryMb", i); err == nil && v > 0 {
		s.MemoryMB = int64(v)
	}
	if v, err := c.Number("cpus", i); err == nil && v > 0 {
		s.CPUs = v
	}
	return s, s.Normalize()
}

func serviceItem(s domain.Service, st domain.ServiceStatus) domain.Item {
	eps := make([]any, 0, len(st.Endpoints))
	for _, e := range st.Endpoints {
		ep := map[string]any{"address": e.Address, "target": e.Target}
		if e.Error != "" {
			ep["error"] = e.Error
		}
		eps = append(eps, ep)
	}
	item := domain.Item{"name": s.Name, "image": s.Image, "replicas": s.Replicas, "ready": st.Ready, "updating": st.Updating,
		"stopped": s.Stopped, "restarts": st.Restarts, "endpoints": eps}
	if st.LastError != "" {
		item["error"] = st.LastError
	}
	return item
}
