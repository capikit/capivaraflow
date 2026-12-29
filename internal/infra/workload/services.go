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

// Services. Every container with ports comes with one of its own
// name (kept by the orchestrator, changed through its owner). A service of
// one's own is kept in the generic table and reaches every container
// whose labels include its match: two containers labelled app=web
// share its traffic by their ready copies, and moving the label from one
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

// workloadLabels are the labels of a workspace's containers, by name.
func (m *Desk) workloadLabels(ctx context.Context, ws string) map[string]map[string]string {
	out := map[string]map[string]string{}
	rows, _ := m.records.Rows(ctx, ws, "container")
	for _, r := range rows {
		out[r.Name] = r.Labels
	}
	return out
}

// matching lists the containers a label service reaches.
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
		if labelsMatch(match, labels[s.Name]) {
			out = append(out, s)
		}
	}
	return out, nil
}

// targetPort is the containers' port a label service's port leads to.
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

// DialService connects to a port of a service: the one a container
// comes with, or one of one's own, which picks among the workloads it
// reaches by their ready copies. Port 0 is its first. Domains go through it.
func (m *Desk) DialService(ctx context.Context, ws, name string, port int) (net.Conn, error) {
	if m.orch == nil {
		return nil, desk.ErrUnavailable
	}
	if s, err := m.orch.Get(ctx, ws, name); err == nil {
		if port == 0 && len(s.Ports) > 0 {
			port = s.Ports[0].Target
		}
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
	// Ready copies weigh, of the version before too while an update is under
	// way: a workload with three gets three times the share.
	type cand struct {
		name  string
		ready int
	}
	var cands []cand
	total := 0
	for _, s := range list {
		st := m.orch.Status(s)
		r := st.Answering()
		if r == 0 && (st.Asleep || st.Waking) {
			r = 1 // a sleeping one takes its share: the connection wakes it, and waits while it wakes
		}
		if r > 0 {
			cands = append(cands, cand{s.Name, r})
			total += r
		}
	}
	if total == 0 {
		return nil, fmt.Errorf("no container that service %s reaches is ready", name)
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

// ServiceAliases are the names a container's new copies are found by in their
// network beyond their own: the services of one's own that reach it.
func (m *Desk) ServiceAliases(ctx context.Context, s domain.Service) []string {
	rows, err := m.records.Rows(ctx, s.WorkspaceID, "service")
	if err != nil || len(rows) == 0 {
		return nil
	}
	labels := m.workloadLabels(ctx, s.WorkspaceID)[s.Name]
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

// labelServiceStatus: ready when some container it reaches is ready.
func (m *Desk) labelServiceStatus(ctx context.Context, ws, name string, spec resource.ServiceSpec) *resource.Status {
	list, _ := m.matching(ctx, ws, spec.Match)
	ready, asleep, by := 0, 0, []string{}
	for _, s := range list {
		os := m.orch.Status(s)
		ready += os.Answering()
		if os.Asleep {
			asleep++
		}
		by = append(by, ref(s))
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
		st.Message = "no container has the labels " + labelText(spec.Match)
	case ready == 0 && asleep > 0:
		st.State, st.Reason = resource.StateIdle, "Asleep"
		st.Summary = strings.Join(ports, ", ") + " (asleep: a connection wakes it)"
	case ready == 0:
		st.State, st.Reason = resource.StateProgressing, "NoReadyCopies"
		st.Message = "no copy of " + strings.Join(by, ", ") + " is ready to answer"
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
		return domain.Invalid("selector", "selector belongs to the service a container comes with; yours chooses its containers with match (app: web)")
	}
	if len(spec.Match) == 0 {
		return domain.Invalid("match", "say which labels the containers it reaches have (match: {app: web})")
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
		return domain.Invalid("name", fmt.Sprintf("service %s comes with %s: change it there, or give yours another name", obj.Name, ref(s)))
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

// serviceName reports whether name may name a service (and what a domain leads to).
func serviceName(name string) bool {
	return domain.ValidServiceName(name)
}

func (k serviceKind) Remove(ctx context.Context, ws string, obj resource.Object, opt desk.Opts) error {
	if obj.Meta != nil && obj.Meta.Owner != "" {
		return domain.Invalid("kind", "service "+obj.Name+" goes away with "+obj.Meta.Owner)
	}
	if _, _, ok := k.m.labelService(ctx, ws, obj.Name); !ok {
		return fmt.Errorf("%w: service %q", domain.ErrNotFound, obj.Name)
	}
	routes, err := k.m.routes().LeadingTo(ctx, ws, "service", obj.Name)
	if err != nil {
		return err
	}
	var by []string
	for _, name := range routes {
		if ref := "domain/" + name; !desk.Dropped(ctx, ref) {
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

// ServiceKind is what a name others reach means: a container, a service of
// one's own, or nothing.
func (m *Desk) ServiceKind(ctx context.Context, ws, name string) string {
	if m.orch == nil {
		return ""
	}
	if s, err := m.orch.Get(ctx, ws, name); err == nil && s.Name == name {
		return "container"
	}
	if _, _, ok := m.labelService(ctx, ws, name); ok {
		return "service"
	}
	for _, kind := range []string{"container", "service"} {
		if desk.IsPlanned(ctx, kind, name) {
			return kind
		}
	}
	return ""
}

// Published are the ports containers publish, in one workspace or in all.
func (m *Desk) Published(ctx context.Context, ws string) ([]domain.Route, error) {
	if m.orch == nil {
		return nil, nil
	}
	list, err := m.orch.List(ctx, ws, "")
	if err != nil {
		return nil, err
	}
	var out []domain.Route
	for _, s := range list {
		for _, p := range s.Publish {
			out = append(out, domain.Route{ID: s.ID, WorkspaceID: s.WorkspaceID, ProjectID: s.ProjectID, Name: ref(s),
				Protocol: domain.ProtocolTCP, ListenPort: p.Server, Service: s.Name, Port: p.Port})
		}
	}
	return out, nil
}

// ServicePort finds the port a domain reaches a service on: the one given,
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
		return 0, domain.Invalid("to", fmt.Sprintf("there is no container %q", name))
	}
	if len(ports) == 0 {
		return 0, domain.Invalid("to", fmt.Sprintf("the container %s says no port: set the one its program listens on (port: 8080)", name))
	}
	if port == 0 {
		return ports[0], nil
	}
	for _, p := range ports {
		if p == port {
			return port, nil
		}
	}
	return 0, domain.Invalid("to", fmt.Sprintf("%s has no port %d", name, port))
}

// Answering is how many ready copies a service has (one asleep counts: a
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
		return st.Answering(), true
	}
	_, spec, ok := m.labelService(ctx, ws, name)
	if !ok {
		return 0, false
	}
	ready := 0
	list, _ := m.matching(ctx, ws, spec.Match)
	for _, s := range list {
		ready += m.orch.Status(s).Answering()
	}
	return ready, true
}
