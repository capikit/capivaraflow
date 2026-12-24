package desk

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

// Plan is what a dry run would have made and deleted.
type Plan map[string]resource.Object

// WithPlan gives ctx an empty plan.
func WithPlan(ctx context.Context) (context.Context, Plan) {
	p := Plan{}
	return context.WithValue(ctx, planKey{}, p), p
}

func (p Plan) Add(o resource.Object) { p[strings.ToLower(o.Kind)+"/"+o.Name] = o }

// Drop notes a resource this dry run would have deleted, so what it used
// is free in the rest of the run.
func Drop(ctx context.Context, kind, name string) {
	if p, ok := ctx.Value(planKey{}).(Plan); ok {
		p["gone:"+kind+"/"+name] = resource.Object{}
	}
}

// Dropped is a resource ("deployment/web") this dry run would have deleted.
func Dropped(ctx context.Context, ref string) bool {
	p, _ := ctx.Value(planKey{}).(Plan)
	_, ok := p["gone:"+ref]
	return ok
}

// Planned is a resource of kind and name this dry run would have made.
func Planned(ctx context.Context, kind, name string) (resource.Object, bool) {
	p, _ := ctx.Value(planKey{}).(Plan)
	o, ok := p[kind+"/"+name]
	return o, ok
}

// PlannedPorts are the ports of a service the dry run would have made: a
// service of one's own, or the one a deployment or pod with ports comes with.
func PlannedPorts(ctx context.Context, name string) ([]int, bool) {
	for _, kind := range []string{"service", "deployment", "pod"} {
		o, ok := Planned(ctx, kind, name)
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

// IsPlanned says whether this dry run would have made it.
func IsPlanned(ctx context.Context, kind, name string) bool {
	_, ok := Planned(ctx, kind, name)
	return ok
}
