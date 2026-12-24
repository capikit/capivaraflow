package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/uptrace/bun"
	"go.yaml.in/yaml/v3"
	"golang.org/x/net/publicsuffix"
)

// Pods and deployments become containers, and routes become domains: a
// domain is the address itself, with what each of its paths leads to, and a
// port of the server that leads to a container is said by the container.
// What was stored is written in the new form, the steps of workflows
// (drafts, published versions and runs not finished) too. The routes table
// is left as it was, read by nothing.
func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			c := &containersAndDomains{tx: tx, domains: map[string]*newDomain{}, routes: map[string]oldRoute{}}
			for _, step := range []func(context.Context) error{
				c.kinds, c.readRoutes, c.saveDomains, c.publish, c.dropClaims, c.firewalls, c.logs, c.graphs,
			} {
				if err := step(ctx); err != nil {
					return err
				}
			}
			return nil
		})
	}, func(context.Context, *bun.DB) error { return nil })
}

// oldRoute is a route as it was: its row, what it said and who declared it.
type oldRoute struct {
	routes
	spec oldRouteSpec
	meta infraResources
}

type oldRouteSpec struct {
	Host      string       `json:"host" yaml:"host"`
	Path      string       `json:"path" yaml:"path"`
	Service   string       `json:"service" yaml:"-"`
	Port      int          `json:"port" yaml:"-"`
	Split     []oldBackend `json:"split" yaml:"-"`
	App       string       `json:"app" yaml:"-"`
	Panel     bool         `json:"panel" yaml:"-"`
	StripPath bool         `json:"stripPath" yaml:"stripPath"`
	TLS       string       `json:"tls" yaml:"tls"`
	Protocol  string       `json:"protocol" yaml:"protocol"`
	Listen    int          `json:"listenPort" yaml:"listenPort"`
	CreatedBy string       `json:"createdBy" yaml:"-"`
}

type oldBackend struct {
	Service string `json:"service" yaml:"service"`
	Port    int    `json:"port" yaml:"port"`
	Weight  int    `json:"weight" yaml:"weight"`
}

func (r oldRouteSpec) tcp() bool { return r.Protocol == "tcp" }

// newDomain is a domain being made of the routes of one address.
type newDomain struct {
	id, workspace, name string
	paths               map[string]any
	tls                 string
	from                []oldRoute
	// workflow declares it, among those that declared its routes.
	workflow string
}

type containersAndDomains struct {
	tx      bun.Tx
	domains map[string]*newDomain // by workspace/address
	routes  map[string]oldRoute   // by workspace/name
	// containers are the names in the services table and services the ones
	// somebody made, by workspace/name.
	containers, services map[string]bool
}

// kinds renames pods and deployments where the kind and the owner of a
// resource are kept.
func (c *containersAndDomains) kinds(ctx context.Context) error {
	var rows []infraResources
	if err := c.tx.NewSelect().Model(&rows).Order("id ASC").Scan(ctx); err != nil {
		return fmt.Errorf("read resources: %w", err)
	}
	var svcs []services
	if err := c.tx.NewSelect().Model(&svcs).Column("id", "workspace_id", "name", "spec").Scan(ctx); err != nil {
		return fmt.Errorf("read containers: %w", err)
	}
	c.containers = map[string]bool{}
	was := map[string]string{} // what each one is, for a name with a row of both
	for _, s := range svcs {
		key := s.WorkspaceID + "/" + s.Name
		c.containers[key], was[key] = true, "deployment"
		if s.Spec["kind"] == "pod" {
			was[key] = "pod"
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		live := func(r infraResources) bool { return r.Kind == was[r.WorkspaceID+"/"+r.Name] }
		return live(rows[i]) && !live(rows[j])
	})
	taken := map[string]bool{}
	c.services = map[string]bool{}
	for _, r := range rows {
		if r.Kind == "service" {
			c.services[r.WorkspaceID+"/"+r.Name] = true
		}
		kind, owner := r.Kind, r.Owner
		if kind == "pod" || kind == "deployment" {
			kind = "container"
		}
		if k, name, _ := strings.Cut(owner, "/"); k == "pod" || k == "deployment" {
			owner = "container/" + name
		}
		if kind == "container" {
			// A name was one or the other; a row left by the one that is
			// gone says nothing any more.
			if key := r.WorkspaceID + "/" + r.Name; taken[key] {
				if _, err := c.tx.NewDelete().Model(&r).WherePK().Exec(ctx); err != nil {
					return err
				}
				continue
			} else {
				taken[key] = true
			}
		}
		if kind == r.Kind && owner == r.Owner {
			continue
		}
		if _, err := c.tx.NewUpdate().Model((*infraResources)(nil)).Set("kind = ?", kind).Set("owner = ?", owner).Where("id = ?", r.ID).Exec(ctx); err != nil {
			return fmt.Errorf("%s %s: %w", r.Kind, r.Name, err)
		}
	}
	return nil
}

// readRoutes groups the routes by address.
func (c *containersAndDomains) readRoutes(ctx context.Context) error {
	var rows []routes
	if err := c.tx.NewSelect().Model(&rows).Order("created_at ASC", "id ASC").Scan(ctx); err != nil {
		return fmt.Errorf("read routes: %w", err)
	}
	for _, row := range rows {
		r := oldRoute{routes: row}
		if err := remarshal(row.Spec, &r.spec); err != nil {
			return fmt.Errorf("route %s: %w", row.Name, err)
		}
		r.spec.Host, r.spec.Path = strings.ToLower(row.Host), row.Path
		err := c.tx.NewSelect().Model(&r.meta).Where("workspace_id = ? AND kind = 'route' AND name = ?", row.WorkspaceID, row.Name).Limit(1).Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			r.meta = infraResources{Labels: "{}"}
		} else if err != nil {
			return err
		}
		c.routes[row.WorkspaceID+"/"+row.Name] = r
		if r.spec.tcp() || r.spec.Host == "" {
			continue // a port of a container; an address nobody wrote is none
		}
		if len(r.spec.Host) > maxDomain {
			continue // longer than a domain can be kept: it leads nowhere
		}
		key := row.WorkspaceID + "/" + r.spec.Host
		d := c.domains[key]
		if d == nil {
			d = &newDomain{id: row.ID, workspace: row.WorkspaceID, name: r.spec.Host, paths: map[string]any{}}
			c.domains[key] = d
		}
		d.from = append(d.from, r)
		d.paths[pathOf(r.spec)] = c.leadsTo(row.WorkspaceID, r.spec)
		d.tls = joinTLS(d.tls, r.spec.TLS)
		if d.workflow == "" {
			d.workflow = r.meta.ManagedWorkflow
		}
	}
	return nil
}

// maxDomain is the longest name a resource has.
const maxDomain = 128

func pathOf(r oldRouteSpec) string {
	if p := strings.TrimSuffix(r.Path, "/"); p != "" {
		return p
	}
	return "/"
}

// joinTLS is one certificate mode for the paths of an address: the one that
// has a certificate wins over off, and a fetched one over the server's.
func joinTLS(a, b string) string {
	rank := map[string]int{"": 0, "off": 1, "manual": 2, "auto": 3}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// leadsTo is what a route reached, as a domain's path says it.
func (c *containersAndDomains) leadsTo(ws string, r oldRouteSpec) any {
	named := func(service string, port int) string {
		kind := "service/"
		if c.containers[ws+"/"+service] || !c.services[ws+"/"+service] {
			kind = "container/"
		}
		if port == 0 {
			return kind + service
		}
		return fmt.Sprintf("%s%s:%d", kind, service, port)
	}
	var to any
	switch {
	case r.Panel:
		to = "panel"
	case r.App != "":
		to = "app/" + r.App
	case len(r.Split) > 0:
		shares := map[string]any{}
		for _, b := range r.Split {
			shares[named(b.Service, b.Port)] = b.Weight
		}
		to = shares
	default:
		to = named(r.Service, r.Port)
	}
	if r.StripPath {
		return map[string]any{"to": to, "stripPath": true}
	}
	return to
}

// fields are the domain's, as they are stored.
func (d *newDomain) fields() map[string]any {
	out := map[string]any{"to": wholeOr(d.paths)}
	// auto is what a name gets by itself, and off what one of this computer does.
	local := d.name == "localhost" || strings.HasSuffix(d.name, ".localhost")
	if d.tls != "" && d.tls != "auto" && !(local && d.tls == "off") {
		out["tls"] = d.tls
	}
	return out
}

// wholeOr writes one path that is all of the address without it.
func wholeOr(paths map[string]any) any {
	if to, ok := paths["/"]; ok && len(paths) == 1 {
		return to
	}
	return paths
}

// saveDomains writes the domains, each over the claim of the same name.
func (c *containersAndDomains) saveDomains(ctx context.Context) error {
	for _, key := range sortedKeys(c.domains) {
		d := c.domains[key]
		spec, err := json.Marshal(d.fields())
		if err != nil {
			return err
		}
		first := d.from[0]
		for _, r := range d.from {
			if d.workflow != "" && r.meta.ManagedWorkflow == d.workflow {
				first = r
				break
			}
		}
		labels := map[string]string{}
		for _, r := range slices.Backward(d.from) {
			_ = json.Unmarshal([]byte(r.meta.Labels), &labels)
		}
		all, err := json.Marshal(labels)
		if err != nil {
			return err
		}
		row := infraResources{ID: d.id, WorkspaceID: d.workspace, ProjectID: first.ProjectID, Kind: "domain", Name: d.name, Spec: string(spec),
			Labels: string(all), Version: 1, ManagedWorkflow: first.meta.ManagedWorkflow, ManagedNode: first.meta.ManagedNode,
			CreatedBy: first.spec.CreatedBy, CreatedAt: first.CreatedAt, UpdatedAt: first.UpdatedAt}
		if _, err := c.tx.NewDelete().Model((*infraResources)(nil)).Where("workspace_id = ? AND kind = 'domain' AND name = ?", d.workspace, d.name).Exec(ctx); err != nil {
			return err
		}
		if _, err := c.tx.NewDelete().Model((*infraResources)(nil)).Where("id = ?", d.id).Exec(ctx); err != nil {
			return err
		}
		if _, err := c.tx.NewInsert().Model(&row).Exec(ctx); err != nil {
			return fmt.Errorf("domain %s: %w", d.name, err)
		}
	}
	_, err := c.tx.NewDelete().Model((*infraResources)(nil)).Where("kind = 'route'").Exec(ctx)
	return err
}

// publish writes each port of the server that led to a container in the
// container.
func (c *containersAndDomains) publish(ctx context.Context) error {
	for _, key := range sortedKeys(c.routes) {
		r := c.routes[key]
		if !r.spec.tcp() {
			continue
		}
		var s services
		err := c.tx.NewSelect().Model(&s).Where("workspace_id = ? AND name = ?", r.WorkspaceID, r.spec.Service).Limit(1).Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			continue // it led to nothing that has ports
		}
		if err != nil {
			return err
		}
		list, _ := s.Spec["publish"].([]any)
		s.Spec["publish"] = append(list, map[string]any{"server": r.spec.Listen, "port": r.spec.Port})
		if _, err := c.tx.NewUpdate().Model(&s).Column("spec").WherePK().Exec(ctx); err != nil {
			return fmt.Errorf("container %s: %w", s.Name, err)
		}
	}
	return nil
}

// dropClaims forgets the domains that were only taken by a route's first
// save: the workspace that uses a name owns the domain now. One that
// another workspace also has a part of is kept, and so is one narrower than
// a registered name (a part of a name many share), so nothing changes hands.
func (c *containersAndDomains) dropClaims(ctx context.Context) error {
	var rows []infraResources
	if err := c.tx.NewSelect().Model(&rows).Where("kind = 'domain'").Order("id ASC").Scan(ctx); err != nil {
		return err
	}
	part := func(name string) string {
		name = strings.TrimPrefix(name, "*.")
		if reg, err := publicsuffix.EffectiveTLDPlusOne(name); err == nil && !strings.HasSuffix(name, ".localhost") {
			return reg
		}
		return name
	}
	for _, claim := range rows {
		if c.domains[claim.WorkspaceID+"/"+claim.Name] != nil || claim.ManagedWorkflow != "" || part(claim.Name) != strings.TrimPrefix(claim.Name, "*.") {
			continue
		}
		used, shared := false, false
		for _, o := range rows {
			name := strings.TrimPrefix(o.Name, "*.")
			switch {
			case o.WorkspaceID != claim.WorkspaceID:
				shared = shared || part(o.Name) == part(claim.Name)
			case c.domains[o.WorkspaceID+"/"+o.Name] != nil:
				used = used || name == claim.Name || strings.HasSuffix(name, "."+claim.Name)
			}
		}
		if !used || shared {
			continue
		}
		if _, err := c.tx.NewDelete().Model((*infraResources)(nil)).Where("id = ?", claim.ID).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

// door is what a firewall and the log call what a route let in through.
func (c *containersAndDomains) door(r oldRoute) string {
	if r.spec.tcp() {
		return "container/" + r.spec.Service
	}
	return r.spec.Host
}

// firewalls say the domains and containers they cover instead of routes.
func (c *containersAndDomains) firewalls(ctx context.Context) error {
	var rows []infraResources
	if err := c.tx.NewSelect().Model(&rows).Where("kind = 'firewall'").Scan(ctx); err != nil {
		return err
	}
	for _, f := range rows {
		var spec map[string]any
		if err := json.Unmarshal([]byte(f.Spec), &spec); err != nil {
			return fmt.Errorf("firewall %s: %w", f.Name, err)
		}
		names, _ := spec["routes"].([]any)
		delete(spec, "routes")
		if len(names) == 0 {
			continue
		}
		domains, containers := []string{}, []string{}
		for _, n := range names {
			r, ok := c.routes[f.WorkspaceID+"/"+fmt.Sprint(n)]
			switch {
			case !ok || (!r.spec.tcp() && c.domains[f.WorkspaceID+"/"+r.spec.Host] == nil):
				// Gone: it must not turn into "covers everything".
				domains = append(domains, fmt.Sprint(n)+".invalid")
			case r.spec.tcp():
				containers = append(containers, r.spec.Service)
			case len(c.domains[f.WorkspaceID+"/"+r.spec.Host].paths) == 1:
				domains = append(domains, r.spec.Host)
			default: // only this one of its paths
				domains = append(domains, r.spec.Host+pathOf(r.spec))
			}
		}
		for field, list := range map[string][]string{"domains": domains, "containers": containers} {
			if sort.Strings(list); len(list) > 0 {
				spec[field] = slices.Compact(list)
			}
		}
		b, err := json.Marshal(spec)
		if err != nil {
			return err
		}
		if _, err := c.tx.NewUpdate().Model((*infraResources)(nil)).Set("spec = ?", string(b)).Where("id = ?", f.ID).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

// logs keeps what is known of each route's visitors and events under its
// domain or container.
func (c *containersAndDomains) logs(ctx context.Context) error {
	for _, key := range sortedKeys(c.routes) {
		r := c.routes[key]
		door := c.door(r)
		if door == "" {
			continue
		}
		if len(door) > 64 {
			sum := sha256.Sum256([]byte(door))
			door = door[:47] + "~" + hex.EncodeToString(sum[:8])
		}
		if _, err := c.tx.NewUpdate().Model((*routeAccess)(nil)).Set("route = ?", door).Where("workspace_id = ? AND route = ?", r.WorkspaceID, r.Name).Exec(ctx); err != nil {
			return err
		}
		if d := c.domains[r.WorkspaceID+"/"+r.spec.Host]; d != nil && !r.spec.tcp() {
			if _, err := c.tx.NewUpdate().Model((*infraEvents)(nil)).Set("kind = 'domain'").Set("object_id = ?", d.id).Set("object_name = ?", d.name).
				Where("workspace_id = ? AND kind = 'route' AND object_id = ?", r.WorkspaceID, r.ID).Exec(ctx); err != nil {
				return err
			}
		}
	}
	// What is left is about routes that are no more.
	_, err := c.tx.NewDelete().Model((*infraEvents)(nil)).Where("kind = 'route'").Exec(ctx)
	return err
}

// graphs writes the steps of workflows in the new form.
func (c *containersAndDomains) graphs(ctx context.Context) error {
	var flows []workflows
	if err := c.tx.NewSelect().Model(&flows).Column("id", "workspace_id", "graph").Scan(ctx); err != nil {
		return fmt.Errorf("read workflows: %w", err)
	}
	for _, f := range flows {
		var versions []workflowVersions
		if err := c.tx.NewSelect().Model(&versions).Column("id", "graph").Where("workflow_id = ?", f.ID).Scan(ctx); err != nil {
			return fmt.Errorf("read versions: %w", err)
		}
		for _, v := range versions {
			if _, changed := c.graph(f.WorkspaceID, f.ID, v.Graph); changed {
				if _, err := c.tx.NewUpdate().Model(&v).Column("graph").WherePK().Exec(ctx); err != nil {
					return err
				}
			}
		}
		declared, changed := c.graph(f.WorkspaceID, f.ID, f.Graph)
		if !changed {
			continue
		}
		if _, err := c.tx.NewUpdate().Model(&f).Column("graph").WherePK().Exec(ctx); err != nil {
			return err
		}
		for name, node := range declared {
			if _, err := c.tx.NewUpdate().Model((*infraResources)(nil)).Set("managed_node = ?", node).
				Where("workspace_id = ? AND kind = 'domain' AND name = ? AND managed_workflow = ?", f.WorkspaceID, name, f.ID).Exec(ctx); err != nil {
				return err
			}
		}
	}
	var running []executions
	if err := c.tx.NewSelect().Model(&running).Column("id", "workspace_id", "workflow_id", "graph").Where("finished_at IS NULL").Scan(ctx); err != nil {
		return fmt.Errorf("read runs: %w", err)
	}
	for _, ex := range running {
		if _, changed := c.graph(ex.WorkspaceID, ex.WorkflowID, ex.Graph); changed {
			if _, err := c.tx.NewUpdate().Model(&ex).Column("graph").WherePK().Exec(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// graph changes a graph's infrastructure steps in place. declared are the
// addresses its steps declare and the step of each.
func (c *containersAndDomains) graph(ws, workflow string, g map[string]any) (declared map[string]string, changed bool) {
	declared = map[string]string{}
	list, _ := g["nodes"].([]any)
	var routeSteps []map[string]any
	containers := map[string]map[string]any{} // the steps that declare one, by name
	for _, n := range list {
		node, _ := n.(map[string]any)
		params, _ := node["params"].(map[string]any)
		text, _ := params["resource"].(string)
		switch node["type"] {
		case "infra.pod", "infra.deployment":
			node["type"], changed = "infra.container", true
			params["resource"] = containerYAML(text)
			if name := yamlName(text); name != "" && node["disabled"] != true {
				containers[name] = params
			}
		case "infra.service":
			if s := strings.NewReplacer("deployment/", "container/", "pod/", "container/").Replace(text); s != text {
				params["resource"], changed = s, true
			}
		case "infra.route":
			routeSteps, changed = append(routeSteps, node), true
		case "infra.action":
			changed = c.action(ws, params) || changed
		}
	}
	first := map[string]map[string]any{}
	paths := map[string]map[string]any{}
	tls := map[string]string{}
	docs := map[string]routeDoc{}
	for _, node := range routeSteps {
		params, _ := node["params"].(map[string]any)
		if params == nil {
			params = map[string]any{}
			node["params"] = params
		}
		text, _ := params["resource"].(string)
		node["type"] = "infra.domain"
		doc, err := readRouteDoc(text)
		title, _ := node["name"].(string)
		switch {
		case err != nil || (doc.spec.Host == "" && !doc.spec.tcp()):
			// It said nothing that can be read; it stays to be written again.
			node["notes"] = joinNotes(node["notes"], "This was a route. Write the domain it is about: name: shop.example.com, to: site.")
		case doc.spec.tcp():
			port := fmt.Sprintf("%d:%d", doc.spec.Listen, doc.spec.Port)
			if p := containers[doc.spec.Service]; p != nil && node["disabled"] != true {
				old, _ := p["resource"].(string)
				p["resource"] = publishYAML(old, port)
			}
			node["disabled"] = true
			node["notes"] = joinNotes(node["notes"], fmt.Sprintf("A port of the server is said by the container now: publish: %q in %s. This step can be removed.", port, doc.spec.Service))
		default:
			host := strings.ToLower(strings.TrimSpace(doc.spec.Host))
			d := c.domains[ws+"/"+host]
			switch {
			case node["disabled"] == true:
				params["resource"] = domainYAML(host, map[string]any{pathOf(doc.spec): c.leadsTo(ws, doc.spec)}, doc.spec.TLS, doc)
			case d != nil && d.workflow != "" && d.workflow != workflow:
				node["disabled"] = true
				node["notes"] = joinNotes(node["notes"], fmt.Sprintf("%s is declared once now, by another workflow, with all of its paths. This step can be removed.", host))
				params["resource"] = domainYAML(host, d.paths, d.tls, doc)
			case first[host] != nil:
				node["disabled"] = true
				node["notes"] = joinNotes(node["notes"], fmt.Sprintf("%s is declared once now, with all of its paths, in the step %q. This step can be removed.", host, first[host]["name"]))
				paths[host][pathOf(doc.spec)] = c.leadsTo(ws, doc.spec)
				tls[host] = joinTLS(tls[host], doc.spec.TLS)
				params["resource"] = domainYAML(host, map[string]any{pathOf(doc.spec): c.leadsTo(ws, doc.spec)}, doc.spec.TLS, doc)
			default:
				first[host], declared[host], docs[host] = node, title, doc
				paths[host] = map[string]any{}
				if d != nil {
					for p, to := range d.paths {
						paths[host][p] = to
					}
					// What the step itself says of its path is newer.
					for _, r := range d.from {
						if r.meta.ManagedWorkflow == workflow {
							delete(paths[host], pathOf(r.spec))
						}
					}
				}
				paths[host][pathOf(doc.spec)] = c.leadsTo(ws, doc.spec)
				tls[host] = doc.spec.TLS
			}
		}
	}
	for host, node := range first {
		node["params"].(map[string]any)["resource"] = domainYAML(host, paths[host], tls[host], docs[host])
	}
	return declared, changed
}

// action changes a step that acts on a resource.
func (c *containersAndDomains) action(ws string, params map[string]any) bool {
	switch params["kind"] {
	case "pod", "deployment":
		params["kind"] = "container"
		if args, ok := params["args"].(map[string]any); ok && args["pod"] != nil {
			args["copy"] = args["pod"]
			delete(args, "pod")
		}
		return true
	case "route":
		params["kind"] = "domain"
		if r, ok := c.routes[ws+"/"+fmt.Sprint(params["name"])]; ok {
			params["name"] = r.spec.Host
			if r.spec.tcp() {
				params["kind"], params["name"] = "container", r.spec.Service
				if params["action"] == "logs" {
					params["action"] = "visits"
				}
			}
		}
		return true
	}
	return false
}

// joinNotes adds to what somebody wrote beside a step.
func joinNotes(was any, more string) string {
	if s, _ := was.(string); strings.TrimSpace(s) != "" {
		return s + "\n\n" + more
	}
	return more
}

// yamlDoc reads one resource, with its fields at the top or under spec.
func yamlDoc(text string) (doc yaml.Node, root, fields *yaml.Node, ok bool) {
	if yaml.Unmarshal([]byte(text), &doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return doc, nil, nil, false
	}
	root = doc.Content[0]
	fields = root
	if s := yamlValue(root, "spec"); s != nil && s.Kind == yaml.MappingNode {
		fields = s
	}
	return doc, root, fields, true
}

func yamlValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func yamlText(doc *yaml.Node, or string) string {
	var b strings.Builder
	e := yaml.NewEncoder(&b)
	e.SetIndent(2)
	if e.Encode(doc) != nil || e.Close() != nil {
		return or
	}
	return b.String()
}

// yamlName is the resource's name, at the top or under metadata.
func yamlName(text string) string {
	_, root, _, ok := yamlDoc(text)
	if !ok {
		return ""
	}
	if n := yamlValue(root, "name"); n != nil {
		return n.Value
	}
	if m := yamlValue(root, "metadata"); m != nil {
		if n := yamlValue(m, "name"); n != nil {
			return n.Value
		}
	}
	return ""
}

// containerYAML renames what a pod or deployment said, keeping the rest and
// the comments. A text that cannot be read stays as it is.
func containerYAML(text string) string {
	doc, root, fields, ok := yamlDoc(text)
	if !ok {
		return text
	}
	if k := yamlValue(root, "kind"); k != nil {
		k.Value = "container"
	}
	for i := 0; i < len(fields.Content); i += 2 {
		switch fields.Content[i].Value {
		case "replicas":
			fields.Content[i].Value = "copies"
		case "ports":
			fields.Content[i].Value = "port"
			if v := fields.Content[i+1]; v.Kind == yaml.SequenceNode && len(v.Content) == 1 {
				fields.Content[i+1] = v.Content[0]
			}
		}
	}
	return yamlText(&doc, text)
}

// publishYAML adds a published port to a container.
func publishYAML(text, port string) string {
	doc, _, fields, ok := yamlDoc(text)
	if !ok {
		return text
	}
	one := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: port, Style: yaml.DoubleQuotedStyle}
	if had := yamlValue(fields, "publish"); had != nil {
		had.Content = append(had.Content, one)
	} else {
		fields.Content = append(fields.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "publish"},
			&yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{one}})
	}
	return yamlText(&doc, text)
}

// routeDoc is a route as a step wrote it.
type routeDoc struct {
	spec    oldRouteSpec
	comment string
	project string
	labels  map[string]string
}

func readRouteDoc(text string) (routeDoc, error) {
	var out routeDoc
	doc, root, fields, ok := yamlDoc(text)
	if !ok {
		return out, fmt.Errorf("not a resource")
	}
	if err := fields.Decode(&out.spec); err != nil {
		return out, err
	}
	var to struct {
		To struct {
			Service string       `yaml:"service"`
			Port    int          `yaml:"port"`
			Split   []oldBackend `yaml:"split"`
			App     string       `yaml:"app"`
			Panel   bool         `yaml:"panel"`
		} `yaml:"to"`
	}
	if err := fields.Decode(&to); err != nil {
		return out, err
	}
	t := to.To
	out.spec.Service, out.spec.Port, out.spec.Split, out.spec.App, out.spec.Panel = t.Service, t.Port, t.Split, t.App, t.Panel
	var meta struct {
		Project  string            `yaml:"project"`
		Labels   map[string]string `yaml:"labels"`
		Metadata struct {
			Project string            `yaml:"project"`
			Labels  map[string]string `yaml:"labels"`
		} `yaml:"metadata"`
	}
	if err := root.Decode(&meta); err != nil {
		return out, err
	}
	out.project, out.labels = meta.Project, meta.Labels
	if out.project == "" {
		out.project = meta.Metadata.Project
	}
	if len(out.labels) == 0 {
		out.labels = meta.Metadata.Labels
	}
	for _, c := range []string{doc.HeadComment, root.HeadComment, root.Content[0].HeadComment} {
		if c != "" {
			out.comment = c
			break
		}
	}
	return out, nil
}

// domainYAML writes a domain as a step declares it.
func domainYAML(name string, paths map[string]any, tls string, from routeDoc) string {
	d := newDomain{name: name, paths: paths, tls: tls}
	fields := d.fields()
	root := &yaml.Node{Kind: yaml.MappingNode}
	add := func(key string, v any) {
		var k, n yaml.Node
		if k.Encode(key) == nil && n.Encode(v) == nil {
			root.Content = append(root.Content, &k, &n)
		}
	}
	add("name", name)
	if from.project != "" {
		add("project", from.project)
	}
	if len(from.labels) > 0 {
		add("labels", from.labels)
	}
	add("to", fields["to"])
	if fields["tls"] != nil {
		add("tls", fields["tls"])
	}
	root.HeadComment = from.comment
	return yamlText(root, "")
}

func remarshal(from, to any) error {
	b, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, to)
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
