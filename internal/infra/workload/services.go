package workload

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"sort"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
)

// Services. Every pod and deployment with ports comes with one of its own
// name (kept by the orchestrator, changed through its owner). A service of
// one's own is kept in the generic table and reaches every deployment and
// pod whose labels include its match: two deployments labelled app=web
// share its traffic by their ready pods, and moving the label from one
// version to the next switches it at once.

const maxServicePorts = 20

// labelService finds a service of one's own.
func (m *Desk) labelService(ctx context.Context, ws, name string) (resource.Object, resource.ServiceSpec, bool) {
	r, err := m.records.Row(ctx, ws, "service", name)
	if err != nil {
		return resource.Object{}, resource.ServiceSpec{}, false
	}
	var spec resource.ServiceSpec
	if json.Unmarshal(r.Spec, &spec) != nil || len(spec.Match) == 0 {
		return resource.Object{}, resource.ServiceSpec{}, false
	}
	return m.records.Object(ctx, r), spec, true
}

// labelsMatch reports whether labels include every pair of match.
func labelsMatch(match, labels map[string]string) bool {
	if len(match) == 0 {
		return false
	}
	for k, v := range match {
		if labels[k] != v {
			return false
		}
	}
	return true
}

// workloadLabels are the labels of a workspace's pods and deployments, by
// "kind/name".
func (m *Desk) workloadLabels(ctx context.Context, ws string) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, kind := range []string{"pod", "deployment"} {
		rows, _ := m.records.Rows(ctx, ws, kind)
		for _, r := range rows {
			out[kind+"/"+r.Name] = r.Labels
		}
	}
	return out
}

// matching lists the pods and deployments a label service reaches.
func (m *Desk) matching(ctx context.Context, ws string, match map[string]string) ([]domain.Service, error) {
	if m.orch == nil {
		return nil, desk.ErrUnavailable
	}
	all, err := m.orch.List(ctx, ws, "")
	if err != nil {
		return nil, err
	}
	labels := m.workloadLabels(ctx, ws)
	var out []domain.Service
	for _, s := range all {
		if labelsMatch(match, labels[workloadKind(s)+"/"+s.Name]) {
			out = append(out, s)
		}
	}
	return out, nil
}

// targetPort is the pods' port a label service's port leads to.
func targetPort(spec resource.ServiceSpec, port int) (int, error) {
	if len(spec.Ports) == 0 {
		return 0, domain.Invalid("port", "the service has no ports")
	}
	if port == 0 {
		port = spec.Ports[0].Port
	}
	for _, p := range spec.Ports {
		if p.Port == port {
			if p.TargetPort > 0 {
				return p.TargetPort, nil
			}
			return p.Port, nil
		}
	}
	return 0, domain.Invalid("port", fmt.Sprintf("the service has no port %d", port))
}

// DialService connects to a port of a service: the one a pod or deployment
// comes with, or one of one's own, which picks among the workloads it
// reaches by their ready pods. Routes go through it.
func (m *Desk) DialService(ctx context.Context, ws, name string, port int) (net.Conn, error) {
	if m.orch == nil {
		return nil, desk.ErrUnavailable
	}
	if _, err := m.orch.Get(ctx, ws, name); err == nil {
		return m.orch.DialService(ctx, ws, name, port)
	}
	_, spec, ok := m.labelService(ctx, ws, name)
	if !ok {
		return nil, fmt.Errorf("%w: service %q", domain.ErrNotFound, name)
	}
	target, err := targetPort(spec, port)
	if err != nil {
		return nil, err
	}
	list, err := m.matching(ctx, ws, spec.Match)
	if err != nil {
		return nil, err
	}
	// Ready pods weigh: a workload with three gets three times the share.
	type cand struct {
		name  string
		ready int
	}
	var cands []cand
	total := 0
	for _, s := range list {
		st := m.orch.Status(s)
		r := st.Ready
		if r == 0 && (st.Asleep || st.Waking) {
			r = 1 // a sleeping one takes its share: the connection wakes it, and waits while it wakes
		}
		if r > 0 {
			cands = append(cands, cand{s.Name, r})
			total += r
		}
	}
	if total == 0 {
		return nil, fmt.Errorf("no pod that service %s reaches is ready", name)
	}
	n := rand.IntN(total)
	first := 0
	for i, c := range cands {
		if n < c.ready {
			first = i
			break
		}
		n -= c.ready
	}
	var last error
	for i := range cands {
		c := cands[(first+i)%len(cands)]
		conn, err := m.orch.DialService(ctx, ws, c.name, target)
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

// ServiceAliases are the names a workload's new pods are found by in their
// network beyond their own: the services of one's own that reach it.
func (m *Desk) ServiceAliases(ctx context.Context, s domain.Service) []string {
	rows, err := m.records.Rows(ctx, s.WorkspaceID, "service")
	if err != nil || len(rows) == 0 {
		return nil
	}
	labels := m.workloadLabels(ctx, s.WorkspaceID)[workloadKind(s)+"/"+s.Name]
	var out []string
	for _, r := range rows {
		var spec resource.ServiceSpec
		if json.Unmarshal(r.Spec, &spec) == nil && labelsMatch(spec.Match, labels) {
			out = append(out, r.Name)
		}
	}
	return out
}

func (k serviceKind) List(ctx context.Context, ws string) ([]resource.Object, error) {
	if k.m.orch == nil {
		return nil, nil
	}
	all, err := k.m.orch.List(ctx, ws, "")
	if err != nil {
		return nil, err
	}
	var out []resource.Object
	for _, s := range all {
		if len(s.Ports) > 0 {
			out = append(out, k.m.serviceObject(ctx, s))
		}
	}
	rows, err := k.m.records.Rows(ctx, ws, "service")
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if o, err := k.Get(ctx, ws, r.Name); err == nil {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (k serviceKind) Get(ctx context.Context, ws, name string) (resource.Object, error) {
	if k.m.orch == nil {
		return resource.Object{}, desk.ErrUnavailable
	}
	if s, err := k.m.orch.Get(ctx, ws, name); err == nil && len(s.Ports) > 0 {
		return k.m.serviceObject(ctx, s), nil
	}
	o, spec, ok := k.m.labelService(ctx, ws, name)
	if !ok {
		return resource.Object{}, fmt.Errorf("%w: service %q", domain.ErrNotFound, name)
	}
	o.Status = k.m.labelServiceStatus(ctx, ws, name, spec)
	return o, nil
}

// labelServiceStatus: ready when some pod it reaches is ready.
func (m *Desk) labelServiceStatus(ctx context.Context, ws, name string, spec resource.ServiceSpec) *resource.Status {
	list, _ := m.matching(ctx, ws, spec.Match)
	ready, asleep, by := 0, 0, []string{}
	for _, s := range list {
		os := m.orch.Status(s)
		ready += os.Ready
		if os.Asleep {
			asleep++
		}
		by = append(by, workloadKind(s)+"/"+s.Name)
	}
	ports := make([]string, 0, len(spec.Ports))
	for _, p := range spec.Ports {
		ports = append(ports, fmt.Sprintf("%s:%d", name, p.Port))
	}
	st := &resource.Status{State: resource.StateReady,
		Summary: fmt.Sprintf("%s → %d ready", strings.Join(ports, ", "), ready),
		Details: map[string]any{"address": ports, "ready": ready, "reaches": by}}
	switch {
	case len(list) == 0:
		st.State, st.Reason = resource.StateProgressing, "NothingMatches"
		st.Message = "no deployment or pod has the labels " + labelText(spec.Match)
	case ready == 0 && asleep > 0:
		st.State, st.Reason = resource.StateIdle, "Asleep"
		st.Summary = strings.Join(ports, ", ") + " (asleep: a connection wakes it)"
	case ready == 0:
		st.State, st.Reason = resource.StateProgressing, "NoReadyPods"
		st.Message = "no pod of " + strings.Join(by, ", ") + " is ready to answer"
	}
	return st
}

func labelText(l map[string]string) string {
	parts := make([]string, 0, len(l))
	for k, v := range l {
		parts = append(parts, k+"="+v)
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func (k serviceKind) Save(ctx context.Context, ws string, obj resource.Object, cur *resource.Object, opt desk.Opts) error {
	if cur != nil && cur.Meta != nil && cur.Meta.Owner != "" {
		return domain.Invalid("name", "service "+obj.Name+" comes with "+cur.Meta.Owner+": change it there")
	}
	var spec resource.ServiceSpec
	if err := resource.DecodeSpec(obj, &spec); err != nil {
		return err
	}
	if spec.Selector != "" {
		return domain.Invalid("selector", "selector belongs to the service a deployment or pod comes with; yours chooses its pods with match (app: web)")
	}
	if len(spec.Match) == 0 {
		return domain.Invalid("match", "say which labels the deployments and pods it reaches have (match: {app: web})")
	}
	if err := resource.ValidLabels(spec.Match); err != nil {
		return domain.Invalid("match", err.Error())
	}
	if len(spec.Ports) == 0 {
		return domain.Invalid("ports", "give the service a port (80, or {port: 80, targetPort: 8080})")
	}
	if len(spec.Ports) > maxServicePorts {
		return domain.Invalid("ports", fmt.Sprintf("a service has %d ports at most", maxServicePorts))
	}
	seen := map[int]bool{}
	for _, p := range spec.Ports {
		if p.Port < 1 || p.Port > 65535 || p.TargetPort < 0 || p.TargetPort > 65535 {
			return domain.Invalid("ports", "a port goes from 1 to 65535")
		}
		if seen[p.Port] {
			return domain.Invalid("ports", fmt.Sprintf("port %d is there twice", p.Port))
		}
		seen[p.Port] = true
	}
	if !serviceName(obj.Name) {
		return domain.Invalid("name", "use lowercase letters, digits and dashes (like web or api-v2)")
	}
	if k.m.orch == nil {
		return desk.ErrUnavailable
	}
	if s, err := k.m.orch.Get(ctx, ws, obj.Name); err == nil {
		return domain.Invalid("name", fmt.Sprintf("service %s comes with %s/%s: change it there, or give yours another name", obj.Name, workloadKind(s), s.Name))
	}
	if opt.DryRun {
		_, err := k.m.records.ProjectRef(ctx, ws, obj.Project)
		return err
	}
	_, err := k.m.records.Save(ctx, ws, obj, spec, nil, "", opt)
	if err == nil {
		err = k.m.routes().Reload(ctx)
	}
	return err
}

// serviceName reports whether name may name a service (and a route's target).
func serviceName(name string) bool {
	err := (&domain.Route{Name: name, Host: "x.example.com", Service: "x", Port: 1}).Normalize()
	return err == nil
}

func (k serviceKind) Remove(ctx context.Context, ws string, obj resource.Object, opt desk.Opts) error {
	if obj.Meta != nil && obj.Meta.Owner != "" {
		return domain.Invalid("kind", "service "+obj.Name+" goes away with "+obj.Meta.Owner)
	}
	if _, _, ok := k.m.labelService(ctx, ws, obj.Name); !ok {
		return fmt.Errorf("%w: service %q", domain.ErrNotFound, obj.Name)
	}
	routes, err := k.m.routes().RoutesTo(ctx, ws, obj.Name)
	if err != nil {
		return err
	}
	var by []string
	for _, name := range routes {
		if ref := "route/" + name; !desk.Dropped(ctx, ref) {
			by = append(by, ref)
		}
	}
	if len(by) > 0 {
		return desk.InUse("service", obj.Name, by)
	}
	if opt.DryRun {
		return nil
	}
	return k.m.records.Delete(ctx, ws, "service", obj.Name)
}

func (k serviceKind) Act(ctx context.Context, ws string, obj *resource.Object, action string, args map[string]any, opt desk.Opts) (any, error) {
	switch action {
	case "request":
		return k.m.Request(ctx, ws, obj.Name, desk.ArgInt(args, "port"), desk.ArgString(args, "method"), desk.ArgString(args, "path"), desk.ArgString(args, "body"))
	case "events":
		if obj.Meta == nil || obj.Meta.Owner == "" {
			return []domain.InfraEvent{}, nil
		}
		return k.m.objectEvents(ctx, ws, domain.EventKindApplication, obj.Name)
	}
	return nil, domain.Invalid("action", "unknown action "+action)
}

// ServicePort finds the port a route reaches a service on: the one given,
// checked, or the service's first.
func (m *Desk) ServicePort(ctx context.Context, ws, name string, port int) (int, error) {
	if m.orch == nil {
		return 0, desk.ErrUnavailable
	}
	var ports []int
	if s, err := m.orch.Get(ctx, ws, name); err == nil {
		for _, p := range s.Ports {
			ports = append(ports, p.Target)
		}
	} else if _, spec, ok := m.labelService(ctx, ws, name); ok {
		for _, p := range spec.Ports {
			ports = append(ports, p.Port)
		}
	} else if pp, ok := desk.PlannedPorts(ctx, name); ok {
		ports = pp
	} else {
		return 0, domain.Invalid("to", fmt.Sprintf("there is no service %q; a pod or deployment with ports makes one, or create one that matches labels", name))
	}
	if len(ports) == 0 {
		return 0, domain.Invalid("to", fmt.Sprintf("service %s has no ports", name))
	}
	if port == 0 {
		return ports[0], nil
	}
	for _, p := range ports {
		if p == port {
			return port, nil
		}
	}
	return 0, domain.Invalid("to", fmt.Sprintf("service %s has no port %d", name, port))
}

// Answering is how many ready pods a service has (one asleep counts: a
// request wakes it), and whether there is such a service.
func (m *Desk) Answering(ctx context.Context, ws, name string) (int, bool) {
	if m.orch == nil {
		return 0, false
	}
	if s, err := m.orch.Get(ctx, ws, name); err == nil {
		st := m.orch.Status(s)
		if st.Asleep {
			return 1, true
		}
		return st.Ready, true
	}
	_, spec, ok := m.labelService(ctx, ws, name)
	if !ok {
		return 0, false
	}
	ready := 0
	list, _ := m.matching(ctx, ws, spec.Match)
	for _, s := range list {
		ready += m.orch.Status(s).Ready
	}
	return ready, true
}
