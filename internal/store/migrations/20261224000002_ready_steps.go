package migrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/uptrace/bun"
	"go.yaml.in/yaml/v3"
)

// The steps "Run an API", "a site", "a database" and "a scheduled task"
// become the steps they stood for: a container (a database's from its
// template), the domain that leads to it, a job. What they made stays as it
// is; the volume and the secret of a database are the container's now, so
// no workflow declares them.
func init() {
	Migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			return (&readySteps{tx}).all(ctx)
		})
	}, func(context.Context, *bun.DB) error { return nil })
}

type readySteps struct{ tx bun.Tx }

func (c *readySteps) all(ctx context.Context) error {
	var flows []workflows
	if err := c.tx.NewSelect().Model(&flows).Column("id", "workspace_id", "graph").Scan(ctx); err != nil {
		return fmt.Errorf("read workflows: %w", err)
	}
	for _, f := range flows {
		changed, err := c.graph(ctx, f.WorkspaceID, f.ID, f.Graph)
		if err != nil {
			return err
		}
		if changed {
			if _, err := c.tx.NewUpdate().Model(&f).Column("graph").WherePK().Exec(ctx); err != nil {
				return err
			}
		}
		var versions []workflowVersions
		if err := c.tx.NewSelect().Model(&versions).Column("id", "graph").Where("workflow_id = ?", f.ID).Scan(ctx); err != nil {
			return fmt.Errorf("read versions: %w", err)
		}
		for _, v := range versions {
			if changed, err := c.graph(ctx, f.WorkspaceID, f.ID, v.Graph); err != nil {
				return err
			} else if changed {
				if _, err := c.tx.NewUpdate().Model(&v).Column("graph").WherePK().Exec(ctx); err != nil {
					return err
				}
			}
		}
	}
	var running []executions
	if err := c.tx.NewSelect().Model(&running).Column("id", "workspace_id", "workflow_id", "graph").Where("finished_at IS NULL").Scan(ctx); err != nil {
		return fmt.Errorf("read runs: %w", err)
	}
	for _, ex := range running {
		if changed, err := c.graph(ctx, ex.WorkspaceID, ex.WorkflowID, ex.Graph); err != nil {
			return err
		} else if changed {
			if _, err := c.tx.NewUpdate().Model(&ex).Column("graph").WherePK().Exec(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// graph changes the steps of a graph in place.
func (c *readySteps) graph(ctx context.Context, ws, workflow string, g map[string]any) (changed bool, err error) {
	list, _ := g["nodes"].([]any)
	edges, _ := g["edges"].([]any)
	for _, n := range list {
		node, _ := n.(map[string]any)
		kind, ok := strings.CutPrefix(fmt.Sprint(node["type"]), "run.")
		if !ok {
			continue
		}
		p, _ := node["params"].(map[string]any)
		s := readyStep{p}
		text := ""
		switch kind {
		case "api", "site":
			text = s.web(kind)
		case "database":
			made, err := c.ownDatabase(ctx, ws, workflow, s)
			if err != nil {
				return false, err
			}
			text = s.database(made)
		case "task":
			text = s.task()
		default:
			continue
		}
		changed = true
		node["type"], node["params"] = "infra.container", map[string]any{"resource": text}
		if kind == "task" {
			node["type"] = "infra.job"
		}
		host := strings.ToLower(s.str("domain", ""))
		if (kind != "api" && kind != "site") || host == "" {
			continue
		}
		step := map[string]any{"id": fmt.Sprint(node["id"], "-domain"), "type": "infra.domain", "name": fmt.Sprint(node["name"], " address")}
		if node["disabled"] == true {
			step["disabled"] = true
		}
		if at, ok := node["position"].(map[string]any); ok {
			x, _ := at["x"].(float64)
			y, _ := at["y"].(float64)
			step["position"] = map[string]any{"x": x + 280, "y": y + 120}
		}
		title := fmt.Sprint(step["name"])
		var other map[string]any
		if node["disabled"] != true {
			if other = domainStep(list, host); other != nil {
				title = fmt.Sprint(other["name"])
			}
		}
		if text, err = c.domain(ctx, ws, workflow, host, s.str("name", ""), fmt.Sprint(node["name"]), title); err != nil {
			return false, err
		}
		if other != nil {
			// An address is declared once: the step that says the rest of
			// it says this too.
			params := other["params"].(map[string]any)
			own, _ := params["resource"].(string)
			params["resource"] = withPaths(own, text)
			continue
		}
		step["params"] = map[string]any{"resource": text}
		list = append(list, step)
		edges = append(edges, map[string]any{"id": fmt.Sprint(node["id"], "-to-domain"), "source": node["id"], "sourcePort": "main", "target": step["id"], "targetPort": "main"})
	}
	if changed {
		g["nodes"], g["edges"] = list, edges
	}
	return changed, nil
}

// domainStep is the step that declares a domain already.
func domainStep(list []any, host string) map[string]any {
	for _, n := range list {
		node, _ := n.(map[string]any)
		params, _ := node["params"].(map[string]any)
		text, _ := params["resource"].(string)
		if node["type"] == "infra.domain" && node["disabled"] != true && strings.ToLower(yamlName(text)) == host {
			return node
		}
	}
	return nil
}

// withPaths is the domain own declares, with the paths only the other text
// has.
func withPaths(own, other string) string {
	doc, _, fields, ok := yamlDoc(own)
	_, _, from, ok2 := yamlDoc(other)
	if !ok || !ok2 {
		return own
	}
	paths := map[string]any{}
	for _, m := range []*yaml.Node{from, fields} { // own last: it is what the step says
		to := yamlValue(m, "to")
		if to == nil {
			continue
		}
		var v any
		if to.Decode(&v) != nil {
			return own
		}
		byPath, isMap := v.(map[string]any)
		for p := range byPath {
			isMap = isMap && strings.HasPrefix(p, "/")
		}
		if !isMap { // a target of its own: all of the address
			byPath = map[string]any{"/": v}
		}
		maps.Copy(paths, byPath)
	}
	var to yaml.Node
	if to.Encode(wholeOr(paths)) != nil {
		return own
	}
	if had := yamlValue(fields, "to"); had != nil {
		*had = to
	} else {
		fields.Content = append(fields.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "to"}, &to)
	}
	return yamlText(&doc, own)
}

// domain is the step of the address a container had, which says what is
// stored of it, and which step declares it now.
func (c *readySteps) domain(ctx context.Context, ws, workflow, host, name, was, node string) (string, error) {
	fields := []field{{"name", host}, {"to", "container/" + name}}
	var row infraResources
	err := c.tx.NewSelect().Model(&row).Where("workspace_id = ? AND kind = 'domain' AND name = ? AND managed_workflow = ?", ws, host, workflow).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return stepYAML(fields), nil
	}
	if err != nil {
		return "", err
	}
	var spec map[string]any
	if json.Unmarshal([]byte(row.Spec), &spec) == nil && spec["to"] != nil {
		fields = []field{{"name", host}, {"to", spec["to"]}, {"tls", spec["tls"]}}
	}
	if row.ManagedNode == was {
		_, err = c.tx.NewUpdate().Model((*infraResources)(nil)).Set("managed_node = ?", node).Where("id = ?", row.ID).Exec(ctx)
	}
	return stepYAML(fields), err
}

// ownDatabase writes in the container of a database how it is opened, and
// lets go of the volume and the secret made for it. made says there is one.
func (c *readySteps) ownDatabase(ctx context.Context, ws, workflow string, s readyStep) (made bool, err error) {
	name, engine := s.str("name", ""), s.str("engine", "postgres")
	n, err := c.tx.NewSelect().Model((*infraResources)(nil)).
		Where("workspace_id = ? AND kind = 'container' AND name = ? AND managed_workflow = ?", ws, name, workflow).Count(ctx)
	if err != nil || n == 0 {
		return false, err
	}
	var svc services
	err = c.tx.NewSelect().Model(&svc).Where("workspace_id = ? AND name = ?", ws, name).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	login := map[string]any{"type": "redis"}
	if engine != "redis" {
		login = map[string]any{"type": "mysql", "user": "root", "database": strings.ReplaceAll(name, "-", "_"), "secret": name, "key": "password"}
		if engine == "postgres" {
			login["type"], login["user"] = "postgres", "postgres"
		}
	}
	svc.Spec["template"], svc.Spec["login"] = engine, login
	if _, err := c.tx.NewUpdate().Model(&svc).Column("spec").WherePK().Exec(ctx); err != nil {
		return false, err
	}
	_, err = c.tx.NewUpdate().Model((*infraResources)(nil)).Set("managed_workflow = ''").Set("managed_node = ''").
		Where("workspace_id = ? AND managed_workflow = ? AND ((kind = 'volume' AND name = ?) OR (kind = 'secret' AND name = ?))", ws, workflow, name+"-data", name).Exec(ctx)
	return true, err
}

// readyStep are the settings of one of these steps, as a form or a file
// wrote them.
type readyStep struct{ params map[string]any }

func (s readyStep) str(name, or string) string {
	if v := s.params[name]; v != nil {
		if t := strings.TrimSpace(fmt.Sprint(v)); t != "" {
			return t
		}
	}
	return or
}

// value is a setting written as a number when it is one.
func (s readyStep) value(name, or string) any {
	var v any
	if text := s.str(name, or); yaml.Unmarshal([]byte(text), &v) == nil {
		return v
	}
	return s.str(name, or)
}

func (s readyStep) env() any {
	out := map[string]any{}
	switch v := s.params["env"].(type) {
	case map[string]any:
		out = v
	case []any:
		for _, row := range v {
			if m, ok := row.(map[string]any); ok && m["name"] != nil && fmt.Sprint(m["name"]) != "" {
				out[strings.TrimSpace(fmt.Sprint(m["name"]))] = m["value"]
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s readyStep) web(kind string) string {
	port, memory, health := "8080", "256", ""
	if kind == "site" {
		port, memory, health = "80", "128", "/"
	}
	return stepYAML([]field{{"name", s.str("name", "")}, {"image", s.str("image", "")}, {"port", s.value("port", port)}, {"copies", s.value("copies", "1")},
		{"memoryMb", s.value("memoryMb", memory)}, {"health", s.str("health", health)}, {"env", s.env()}})
}

func (s readyStep) database(made bool) string {
	engine := s.str("engine", "postgres")
	version := map[string]string{"postgres": "17", "mysql": "8", "mariadb": "11", "redis": "7"}[engine]
	disk := s.value("sizeMb", "2048")
	if made {
		disk = nil // its volume is there, with its size
	}
	return stepYAML([]field{{"name", s.str("name", "")}, {"template", engine}, {"image", engine + ":" + s.str("version", version)},
		{"diskMb", disk}, {"memoryMb", s.value("memoryMb", "512")}})
}

func (s readyStep) task() string {
	limit := s.value("timeoutMin", "30")
	if n, ok := limit.(int); ok {
		limit = n * 60
	}
	var command any
	if c := s.str("command", ""); c != "" {
		command = []any{"sh", "-c", c}
	}
	return stepYAML([]field{{"name", s.str("name", "")}, {"image", s.str("image", "")}, {"command", command}, {"schedule", s.str("schedule", "")},
		{"timeoutSec", limit}, {"env", s.env()}})
}

type field struct {
	name  string
	value any
}

// stepYAML writes the fields that say something, in this order.
func stepYAML(fields []field) string {
	var b strings.Builder
	for _, f := range fields {
		if f.value == nil || (f.value == "" && f.name != "name") {
			continue
		}
		e := yaml.NewEncoder(&b)
		e.SetIndent(2)
		_ = e.Encode(map[string]any{f.name: f.value})
		_ = e.Close()
	}
	return b.String()
}
