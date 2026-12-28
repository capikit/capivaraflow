package desk

import (
	"context"
	"encoding/json"
	"strings"

	"capivaraflow/internal/infra/resource"
)

// A dry run of a file (diff, apply --dry-run) changes nothing, so a
// resource the file creates is not there when a later one refers to it (a
// domain to a container, a container on a volume). The plan remembers what the dry
// run would have made, and the reference checks accept it.

type planKey struct{}

// Plan is what a dry run would have made and deleted.
type Plan map[string]resource.Object

// WithPlan gives ctx an empty plan.
func WithPlan(ctx context.Context) (context.Context, Plan) {
	p := Plan{}
	return context.WithValue(ctx, planKey{}, p), p
}

// PlanFrom is the plan ctx carries, if it is a dry run's.
func PlanFrom(ctx context.Context) (Plan, bool) {
	p, ok := ctx.Value(planKey{}).(Plan)
	return p, ok
}

// Add notes a resource the dry run would have made.
func (p Plan) Add(o resource.Object) { p[strings.ToLower(o.Kind)+"/"+o.Name] = o }

// Drop notes a resource this dry run would have deleted, so what it used
// is free in the rest of the run.
func Drop(ctx context.Context, kind, name string) {
	if p, ok := ctx.Value(planKey{}).(Plan); ok {
		p["gone:"+kind+"/"+name] = resource.Object{}
	}
}

// Dropped is a resource ("container/web") this dry run would have deleted.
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
// service of one's own, or the one a container with ports comes with.
func PlannedPorts(ctx context.Context, name string) ([]int, bool) {
	for _, kind := range []string{"service", "container"} {
		o, ok := Planned(ctx, kind, name)
		if !ok {
			continue
		}
		field := "ports"
		if kind == "container" {
			field = "port"
		}
		var ports resource.Ports
		if v := o.Spec[field]; v != nil {
			b, _ := json.Marshal(v)
			_ = json.Unmarshal(b, &ports)
		}
		var out []int
		for _, p := range ports {
			out = append(out, p.Port)
		}
		if kind != "service" && len(out) == 0 {
			continue // no ports, no service
		}
		return out, true
	}
	return nil, false
}

type comingKey struct{}

// WithComing says what the file being applied is about to make, for a
// firewall to name what comes after it. A dry run also knows of the apps
// made together with it.
func WithComing(ctx context.Context, objs []resource.Object, opt Opts) context.Context {
	coming := map[string]resource.Object{}
	for _, o := range objs {
		coming[o.Kind+"/"+o.Name] = o
	}
	if opt.DryRun {
		for _, app := range opt.Apps {
			coming["app/"+app] = resource.Object{Kind: "app", Name: app}
		}
	}
	return context.WithValue(ctx, comingKey{}, coming)
}

// Coming is a resource as the file being applied writes it, or as this dry
// run would have made it: only the fields the file has.
func Coming(ctx context.Context, kind, name string) (resource.Object, bool) {
	if o, ok := Planned(ctx, kind, name); ok {
		return o, true
	}
	coming, _ := ctx.Value(comingKey{}).(map[string]resource.Object)
	o, ok := coming[kind+"/"+name]
	return o, ok
}

// AllComing are the resources of a kind in the file being applied.
func AllComing(ctx context.Context, kind string) []resource.Object {
	coming, _ := ctx.Value(comingKey{}).(map[string]resource.Object)
	var out []resource.Object
	for _, o := range coming {
		if o.Kind == kind {
			out = append(out, o)
		}
	}
	return out
}

// IsPlanned says whether this dry run would have made it.
func IsPlanned(ctx context.Context, kind, name string) bool {
	_, ok := Planned(ctx, kind, name)
	return ok
}
