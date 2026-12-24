package native

import (
	"errors"
	"fmt"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/nodes"
)

// Intent steps: "Run an API", "Run a database", "Run a site", "Run a
// scheduled task". Each holds a few plain settings and declares the
// resources that do it (resource.Intents); publishing the workflow makes
// them, exactly as the steps that declare one resource do. When a run
// reaches the step it passes on how to reach what it runs.

func intentSteps() []nodes.Node {
	var out []nodes.Node
	for _, in := range resource.Intents() {
		out = append(out, intentStep(in))
	}
	return out
}

func intentStep(in resource.Intent) nodes.Node {
	var params []nodes.ParamSpec
	var names []string
	for _, p := range in.Params {
		spec := nodes.ParamSpec{Name: p.Name, Label: p.Label, Description: p.Help, Required: p.Required, Default: p.Default, NoExpr: true, Advanced: p.Advanced}
		switch p.Type {
		case "int":
			spec.Type = nodes.TNumber
		case "options":
			spec.Type = nodes.TOptions
			for _, o := range p.Options {
				spec.Options = append(spec.Options, nodes.Option{Value: o, Label: o})
			}
		case "keyvalue":
			spec.Type = nodes.TKeyValue
		default:
			spec.Type = nodes.TString
		}
		params = append(params, spec)
		names = append(names, p.Name)
	}
	return define(nodes.Descriptor{
		Type: resource.IntentPrefix + in.Name, DisplayName: in.Title, Category: "infra", Layer: "infra", Icon: in.Icon, Risk: nodes.RiskRead, Check: true,
		Description: in.Help,
		Params:      params,
		AgentHints: fmt.Sprintf("Prefer this step to separate infra.* steps when it fits: it declares %s, with sensible defaults. Settings: %s. "+
			"Publishing the workflow makes the resources (managed by this workflow; change them here). When a run reaches the step it outputs "+
			"{name, kind, state, reason, host, port, url?, secret?} of what it runs: host is the name other containers of the workspace use. "+
			"For anything these settings do not cover (helpers, several ports, files), use the infra.* steps instead, not both for the same name.",
			in.Makes, strings.Join(names, ", ")),
	}, func(c nodes.Context) (nodes.Result, error) {
		objs, err := in.Expand(c.Node().Params)
		if err != nil {
			return nil, err
		}
		infra, err := c.Infra()
		if err != nil {
			return nil, err
		}
		main := objs[0]
		o, err := infra.Get(c.Ctx(), c.WorkspaceID(), main.Kind, main.Name)
		if errors.Is(err, domain.ErrNotFound) {
			return nil, fmt.Errorf("%s %q does not exist yet: publish the workflow to create it", main.Kind, main.Name)
		}
		if err != nil {
			return nil, err
		}
		item := domain.Item{"kind": o.Kind, "name": o.Name}
		if o.Status != nil {
			item["state"], item["reason"], item["message"], item["summary"] = o.Status.State, o.Status.Reason, o.Status.Message, o.Status.Summary
		}
		for _, r := range objs {
			switch r.Kind {
			case "deployment":
				item["host"] = r.Name
				if ports, _ := r.Spec["ports"].([]any); len(ports) > 0 {
					item["port"] = ports[0]
				}
			case "route":
				item["url"] = "https://" + fmt.Sprint(r.Spec["host"])
			case "secret":
				// Where the password is, never the password.
				item["secret"] = map[string]any{"name": r.Name, "key": "password"}
			case "volume":
				item["volume"] = r.Name
			}
		}
		return nodes.Result{"main": {item}}, nil
	})
}
