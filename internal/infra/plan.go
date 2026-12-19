package infra

import (
	"context"
	"encoding/json"
	"strings"

	"capivaraflow/internal/infra/resource"
)

// A dry run of a file (diff, apply --dry-run) changes nothing, so a
// resource the file creates is not there when a later one refers to it (a
// route to a service, a pod on a volume). The plan remembers what the dry
// run would have made, and the reference checks accept it.

type planKey struct{}

type plan map[string]resource.Object

func withPlan(ctx context.Context) (context.Context, plan) {
	p := plan{}
	return context.WithValue(ctx, planKey{}, p), p
}

func (p plan) add(o resource.Object) { p[strings.ToLower(o.Kind)+"/"+o.Name] = o }

// drop notes a resource this dry run would have deleted, so what it used
// is free in the rest of the run.
func drop(ctx context.Context, kind, name string) {
	if p, ok := ctx.Value(planKey{}).(plan); ok {
		p["gone:"+kind+"/"+name] = resource.Object{}
	}
}

// dropped is a resource ("deployment/web") this dry run would have deleted.
func dropped(ctx context.Context, ref string) bool {
	p, _ := ctx.Value(planKey{}).(plan)
	_, ok := p["gone:"+ref]
	return ok
}

// planned is a resource of kind and name this dry run would have made.
func planned(ctx context.Context, kind, name string) (resource.Object, bool) {
	p, _ := ctx.Value(planKey{}).(plan)
	o, ok := p[kind+"/"+name]
	return o, ok
}

// plannedPorts are the ports of a service the dry run would have made: a
// service of one's own, or the one a deployment or pod with ports comes with.
func plannedPorts(ctx context.Context, name string) ([]int, bool) {
	for _, kind := range []string{"service", "deployment", "pod"} {
		o, ok := planned(ctx, kind, name)
		if !ok {
			continue
		}
		var spec struct {
			Ports []resource.Port `json:"ports"`
		}
		b, _ := json.Marshal(map[string]any{"ports": o.Spec["ports"]})
		_ = json.Unmarshal(b, &spec)
		var out []int
		for _, p := range spec.Ports {
			out = append(out, p.Port)
		}
		if kind != "service" && len(out) == 0 {
			continue // no ports, no service
		}
		return out, true
	}
	return nil, false
}

func isPlanned(ctx context.Context, kind, name string) bool {
	_, ok := planned(ctx, kind, name)
	return ok
}
