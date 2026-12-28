package native

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/nodes"
)

// Infrastructure in a workflow. A declaring step ("infra.container",
// "infra.domain"...) holds one resource as YAML: publishing the workflow
// creates or updates it; removing the step deletes nothing (the resource
// stays, with no owner). While the step is there the resource is the
// workflow's: changed only through it, operated anywhere. When a run
// reaches the step, it passes on the resource's state. The apply step
// (infra_apply.go) changes resources during a run, as files say. The action
// step does what is not a change of fields: restart a container after a
// build, run a job, roll back.

// infraIcons are the steps' icons, by kind.
var infraIcons = map[string]string{"container": "box", "service": "share-2", "domain": "globe", "job": "play",
	"volume": "hard-drive", "secret": "key-round", "config": "file-cog", "network": "network"}

func infraSteps() []nodes.Node {
	var out []nodes.Node
	for _, k := range resource.Kinds() {
		if k.Declarable {
			out = append(out, declareStep(k))
		}
	}
	return append(out, infraApply(), infraAction())
}

func declareStep(k resource.Kind) nodes.Node {
	var fields []string
	for _, f := range k.Fields {
		if !f.WriteOnly {
			fields = append(fields, f.Name)
		}
	}
	example := map[string]string{
		"container": "name: api\nimage: ghcr.io/me/api:1.2\nport: 8080\ncopies: 2",
		"service":   "name: web\nmatch: {app: web}\nports: [80]",
		"domain":    "name: api.example.com\nto: api",
		"job":       "name: backup\nimage: alpine:3\ncommand: [sh, -c, \"tar czf /backup/x.tgz /data\"]\nschedule: \"0 3 * * *\"",
		"volume":    "name: data\nsizeMb: 2048",
		"secret":    "name: db",
		"config":    "name: nginx\ndata:\n  LOG_LEVEL: info",
		"network":   "name: backend",
	}[k.Name]
	desc := "Declares a resource of this workflow: publishing the workflow creates or updates it. Removing this step deletes nothing: the resource stays as it is, with no owner, until somebody deletes it."
	hint := fmt.Sprintf("Declares one %s as YAML in %q (no kind: line): %s. Fields: %s. Publishing the workflow applies it; the resource is then managed by this workflow (edit it here). "+
		"When a run reaches the step it outputs the resource's state {kind,name,state,reason,summary} (a container: host, port, secret too; a domain: url). Example %q: %q.",
		k.Name, "resource", k.Help, strings.Join(fields, ", "), "resource", example)
	if k.Name == "container" {
		hint += " A ready structure takes few lines: name: shop-db, template: postgres (it writes the image, port, volume and a password of its own); " +
			"a step that queries it then says connection: container/shop-db, and one that uses it as its database says with: {database: shop-db}."
	}
	if k.Name == "secret" {
		hint += " A secret's values are never written in a workflow: set them with `capi secret edit NAME --data KEY=VALUE` or on the Infrastructure page."
	}
	return define(nodes.Descriptor{
		Type: "infra." + k.Name, DisplayName: k.Title, Category: "infra", Layer: "infra", Icon: infraIcons[k.Name], Risk: nodes.RiskRead, Check: true,
		Description: desc,
		Params: []nodes.ParamSpec{
			{Name: "resource", Label: k.Title, Type: nodes.TCode, Language: "yaml", NoExpr: true, Required: true, Default: example,
				Description: k.Help},
		},
		AgentHints: hint,
	}, func(c nodes.Context) (nodes.Result, error) {
		in, err := c.Infra()
		if err != nil {
			return nil, err
		}
		text, _ := c.Raw("resource").(string)
		objs, err := resource.DecodeAs([]byte(text), k.Name)
		if err != nil || len(objs) != 1 {
			return nil, fmt.Errorf("write one %s in YAML (name: …)", k.Name)
		}
		o, err := in.Get(c.Ctx(), c.WorkspaceID(), k.Name, objs[0].Name)
		if errors.Is(err, domain.ErrNotFound) {
			return nil, fmt.Errorf("%s %q does not exist yet: publish the workflow to create it", k.Name, objs[0].Name)
		}
		if err != nil {
			return nil, err
		}
		item := domain.Item{"kind": o.Kind, "name": o.Name}
		stateOf(item, o)
		reachedAt(item, o)
		return nodes.Result{"main": {item}}, nil
	})
}

// stateOf adds how a resource is doing to what a step passes on.
func stateOf(item domain.Item, o resource.Object) {
	if o.Status != nil {
		item["state"], item["reason"], item["message"], item["summary"] = o.Status.State, o.Status.Reason, o.Status.Message, o.Status.Summary
	}
}

// reachedAt adds to what a step passes on how the resource is reached: a
// container's name on the workspace's network and its port, where its
// password is (never the password), a domain's address.
func reachedAt(item domain.Item, o resource.Object) {
	switch o.Kind {
	case "domain":
		item["url"] = "https://" + o.Name
	case "container":
		var cs resource.ContainerSpec
		if resource.DecodeSpec(o, &cs) != nil {
			return
		}
		item["host"] = o.Name
		if len(cs.Port) > 0 {
			item["port"] = cs.Port[0].Port
		}
		if cs.Login != nil && cs.Login.Secret != "" {
			item["secret"] = map[string]any{"name": cs.Login.Secret, "key": cs.Login.Key}
		}
	}
}

// stepActions are the actions a running workflow may do: calls, not
// streams or terminals, and not ownership changes.
func stepActions() (kinds []nodes.Option, reads map[string]nodes.Risk) {
	reads = map[string]nodes.Risk{}
	for _, k := range resource.Kinds() {
		has := false
		for _, a := range k.Actions {
			if a.Mode != resource.ModeCall || a.Name == "attach" || a.Name == "detach" {
				continue
			}
			has = true
			switch {
			case !a.Write:
				reads[a.Name] = nodes.RiskRead
			case a.Name == "remove" || a.Name == "prune":
				reads[a.Name] = nodes.RiskDestructive
			}
		}
		if has {
			kinds = append(kinds, nodes.Option{Value: k.Name, Label: k.Title})
		}
	}
	return kinds, reads
}

// settling are the actions of a container whose outcome is known only when
// its new copies are ready, or refused.
var settling = []string{"restart", "start", "rollback"}

// lifecycle are those done once however many items ask for them.
var lifecycle = append([]string{"stop"}, settling...)

func infraAction() nodes.Node {
	kinds, risks := stepActions()
	return define(nodes.Descriptor{
		Type: "infra.action", DisplayName: "Infrastructure action", Category: "infra", Layer: "infra", Icon: "zap", Risk: nodes.RiskWrite,
		RiskBy:      &nodes.RiskBy{Param: "action", Values: risks},
		Description: "Does an action of a resource during a run: restart a container after a new image is built, roll it back, run a job, read its events.",
		Params: []nodes.ParamSpec{
			{Name: "kind", Label: "Kind", Type: nodes.TOptions, Options: kinds, Default: "container", NoExpr: true},
			{Name: "name", Label: "Name", Type: nodes.TString, Required: true, Placeholder: "api"},
			{Name: "action", Label: "Action", Type: nodes.TString, Required: true, Placeholder: "restart",
				Description: "restart, rollback, stop, start, run (a job), revisions, events… (capi explain infrastructure lists each kind's actions)"},
			{Name: "args", Label: "Arguments", Type: nodes.TJSON, Placeholder: `{"revision": 2}`},
			{Name: "wait", Label: "Wait until it works", Type: nodes.TBoolean, Default: true, ShowIf: map[string][]string{"kind": {"container"}, "action": settling},
				Description: "The step ends when every new copy is ready, and fails with the reason when the new version is refused."},
		},
		AgentHints: `Does one action of a resource, once per input item (the same restart, start, stop or rollback asked for by several items is done once): {"kind":"container","name":"api","action":"restart"}; a job: {"kind":"job","name":"backup","action":"run"}; ` +
			`rolling back: {"kind":"container","name":"api","action":"rollback","args":{"revision":3}}. Output: the action's answer. ` +
			`After restart, start or rollback of a container it waits until every new copy is ready and adds {state,reason,message,summary}; when the new version is refused (it keeps ending, or is not ready in time) ` +
			`the step fails with the reason and the last lines it wrote, and the version before stays. "wait": false goes on at once instead. ` +
			`Usual CI: trigger.git -> git.fetch -> image.build (local/api) -> infra.action restart of the container that runs local/api:latest; with infra.apply after git.fetch, the push also brings what the container is. ` +
			`To change fields (image, copies), edit the declaring step and publish, or use the infra tools: actions never change fields.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		in, err := c.Infra()
		if err != nil {
			return nil, err
		}
		kind, _ := c.Raw("kind").(string)
		seen := asked{}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			name, err := c.String("name", i)
			if err != nil {
				return nil, err
			}
			action, err := c.String("action", i)
			if err != nil {
				return nil, err
			}
			name, action = strings.TrimSpace(name), strings.TrimSpace(action)
			if name == "" || action == "" {
				return nil, errors.New("set the resource's name and the action")
			}
			if action == "attach" || action == "detach" {
				return nil, errors.New("a running workflow does not attach or detach resources")
			}
			var args map[string]any
			if v, err := c.Param("args", i); err == nil && v != nil && v != "" {
				m, ok := v.(map[string]any)
				if !ok {
					return nil, errors.New("arguments are an object, like {\"revision\": 2}")
				}
				args = m
			}
			if kind == "container" && slices.Contains(lifecycle, action) && !seen.first(i, name, action, args) {
				return nil, nil
			}
			if c.Check() {
				return []domain.Item{{"kind": kind, "name": name, "action": action, "changed": true}}, nil
			}
			res, err := in.Act(c.Ctx(), c.WorkspaceID(), c.WorkflowID(), kind, name, action, args)
			if err != nil {
				return nil, err
			}
			c.Audit("infra."+action, kind+"/"+name, args)
			item := domain.Item{"kind": kind, "name": name, "action": action}
			switch v := res.(type) {
			case map[string]any:
				for k, x := range v {
					item[k] = x
				}
			default:
				item["result"] = v
			}
			if wait, _ := c.Bool("wait", i); wait && kind == "container" && slices.Contains(settling, action) {
				o, err := in.Settle(c.Ctx(), c.WorkspaceID(), name)
				if err != nil {
					return nil, err
				}
				stateOf(item, o)
			}
			return []domain.Item{item}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Result{"main": out}, nil
	})
}
