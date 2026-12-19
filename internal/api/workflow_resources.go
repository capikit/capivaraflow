package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/nodes"
)

// What a workflow is tied to, for the editor's Resources panel: the tables and
// infrastructure its steps use, the apps whose blocks call it, and what the
// assistant created in its conversation. Each item says whether it still
// exists, so a name a step points at but nobody created shows up as missing.

// linked is one table, app or piece of infrastructure tied to a workflow.
type linked struct {
	// Kind: table, app, application, route, job or image.
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	ID     string `json:"id,omitempty"` // apps
	Exists bool   `json:"exists"`
	State  string `json:"state,omitempty"` // infrastructure: running, stopped, idle…
	Rows   *int64 `json:"rows,omitempty"`  // tables
	// Via says how it is tied: "steps" (a step uses it), "app" (an app's
	// block calls the workflow), "assistant" (created in its conversation).
	Via   []string `json:"via"`
	Steps []string `json:"steps,omitempty"` // names of the steps that use it
}

type linkSet struct {
	order []*linked
	by    map[string]*linked
}

func (l *linkSet) add(kind, name, via, step string) *linked {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, "{{") {
		return nil // empty, or chosen by an expression at run time
	}
	if l.by == nil {
		l.by = map[string]*linked{}
	}
	key := kind + "\x00" + strings.ToLower(name)
	it, ok := l.by[key]
	if !ok {
		it = &linked{Kind: kind, Name: name}
		l.by[key] = it
		l.order = append(l.order, it)
	}
	if !contains(it.Via, via) {
		it.Via = append(it.Via, via)
	}
	if step != "" && !contains(it.Steps, step) {
		it.Steps = append(it.Steps, step)
	}
	return it
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// stepLinks adds what the workflow's steps use: parameters that name a table,
// and the job or application an infrastructure step works on.
func stepLinks(l *linkSet, wf domain.Workflow, reg *nodes.Registry) {
	for _, n := range wf.Graph.Nodes {
		str := func(k string) string { v, _ := n.Params[k].(string); return v }
		if reg != nil {
			if node, ok := reg.Get(n.Type); ok {
				for _, p := range node.Descriptor().Params {
					if p.Type == nodes.TTable {
						l.add("table", str(p.Name), "steps", n.Name)
					}
				}
			}
		}
		switch {
		case n.Type == "job.run":
			l.add("job", str("job"), "steps", n.Name)
		case n.Type == "infra.action":
			l.add(str("kind"), str("name"), "steps", n.Name)
		case strings.HasPrefix(n.Type, infra.NodePrefix):
			kind := strings.TrimPrefix(n.Type, infra.NodePrefix)
			if objs, err := resource.DecodeAs([]byte(str(infra.NodeParam)), kind); err == nil && len(objs) == 1 {
				l.add(kind, objs[0].Name, "steps", n.Name)
			}
		}
	}
}

// appLinks adds the apps with a block (form, button) that calls the workflow,
// by id or by name.
func appLinks(l *linkSet, wf domain.Workflow, apps []domain.App) {
	for _, a := range apps {
		for _, p := range a.Pages {
			for _, b := range p.AllBlocks() {
				if ref := propStr(b.Props, "workflow"); ref != "" && (ref == wf.ID || strings.EqualFold(ref, wf.Name)) {
					if it := l.add("app", a.Name, "app", ""); it != nil {
						it.ID = a.ID
					}
				}
			}
		}
	}
}

// assistantLinks adds what the assistant created in the conversation: tables
// (create_table), apps (save_app) and infrastructure (apply_infra), from the
// calls that did not fail.
func assistantLinks(l *linkSet, msgs []domain.Message) {
	var calls []llm.Part
	failed := map[string]bool{}
	for _, m := range msgs {
		var parts []llm.Part
		if json.Unmarshal(m.Parts, &parts) != nil {
			continue
		}
		for _, p := range parts {
			switch p.Type {
			case "tool_call":
				calls = append(calls, p)
			case "tool_result":
				if p.IsError {
					failed[p.ID] = true
				}
			}
		}
	}
	for _, c := range calls {
		if failed[c.ID] {
			continue
		}
		var in map[string]any
		if json.Unmarshal(c.Input, &in) != nil {
			continue
		}
		switch c.Name {
		case "create_table":
			name, _ := in["name"].(string)
			l.add("table", name, "assistant", "")
		case "save_app":
			app, _ := in["app"].(map[string]any)
			name, _ := app["name"].(string)
			l.add("app", name, "assistant", "")
		case "apply_infra", "create_infra":
			text, _ := in["yaml"].(string)
			for _, kn := range infraKindNames(text) {
				l.add(kn[0], kn[1], "assistant", "")
			}
		}
	}
}

// infraKindNames reads the kind and name of each resource of an
// infrastructure file.
func infraKindNames(text string) [][2]string {
	objs, err := resource.Decode([]byte(text))
	if err != nil {
		return nil
	}
	var out [][2]string
	for _, o := range objs {
		if k := resource.KindOf(o.Kind); k != nil && o.Name != "" {
			out = append(out, [2]string{k.Name, o.Name})
		}
	}
	return out
}

// workflowResources answers GET /workspaces/{ws}/workflows/{id}/resources.
func (s *Server) workflowResources(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.collectResources(r.Context(), wf))
}

func (s *Server) collectResources(ctx context.Context, wf domain.Workflow) map[string]any {
	var l linkSet
	var reg *nodes.Registry
	if s.Engine != nil {
		reg = s.Engine.Registry()
	}
	stepLinks(&l, wf, reg)
	apps, _ := s.Store.ListApps(ctx, wf.WorkspaceID)
	appLinks(&l, wf, apps)
	if conv, err := s.Store.ConversationForWorkflow(ctx, wf, wf.CreatedBy); err == nil {
		if msgs, err := s.Store.Messages(ctx, conv.ID); err == nil {
			assistantLinks(&l, msgs)
		}
	}

	// Whether each one exists now, and its state.
	for _, a := range apps {
		for _, it := range l.order {
			if it.Kind == "app" && (it.ID == a.ID || strings.EqualFold(it.Name, a.Name) || strings.EqualFold(it.Name, a.Slug)) {
				it.ID, it.Name, it.Exists = a.ID, a.Name, true
			}
		}
	}
	if s.UserData != nil {
		if tables, err := s.UserData.ListTables(ctx, wf.WorkspaceID); err == nil {
			for _, t := range tables {
				if it := l.by["table\x00"+strings.ToLower(t.Name)]; it != nil {
					rows := t.Rows
					it.Name, it.Exists, it.Rows = t.Name, true, &rows
				}
			}
		}
	}
	if s.Infra != nil {
		for _, it := range l.order {
			if it.Kind == "table" || it.Kind == "app" {
				continue
			}
			if o, err := s.Infra.Get(ctx, wf.WorkspaceID, it.Kind, it.Name); err == nil {
				it.Exists = true
				if o.Status != nil {
					it.State = o.Status.State
				}
			}
		}
	}

	out := map[string][]*linked{"tables": {}, "apps": {}, "infra": {}}
	for _, it := range l.order {
		switch it.Kind {
		case "table":
			out["tables"] = append(out["tables"], it)
		case "app":
			out["apps"] = append(out["apps"], it)
		default:
			out["infra"] = append(out["infra"], it)
		}
	}
	for _, list := range out {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Kind != list[j].Kind {
				return list[i].Kind < list[j].Kind
			}
			return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
		})
	}
	return map[string]any{"tables": out["tables"], "apps": out["apps"], "infra": out["infra"]}
}
