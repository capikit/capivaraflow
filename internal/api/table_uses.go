package api

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// What uses a table, for whoever is about to delete it, or to rename or delete
// one of its columns: nothing adjusts a step or a block by itself.

// tableUse is a workflow or an app that names a table.
type tableUse struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Steps []string `json:"steps,omitempty"` // of a workflow
}

// tableUses answers GET /workspaces/{ws}/tables/{table}/uses: the workflows
// (as edited and as published) and the apps that name the table. With ?column=
// only the ones whose steps or blocks also mention that column.
func (s *Server) tableUses(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	t, err := st.GetTable(r.Context(), wsID(r), chi.URLParam(r, "table"))
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	wfs, err := s.Store.WorkflowsIn(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	apps, err := s.Store.ListApps(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	mentions := mentioned(r.URL.Query().Get("column"))
	var reg *nodes.Registry
	if s.Engine != nil {
		reg = s.Engine.Registry()
	}
	out := struct {
		Workflows []tableUse `json:"workflows"`
		Apps      []tableUse `json:"apps"`
	}{[]tableUse{}, []tableUse{}}
	for _, wf := range wfs {
		graphs := []domain.Graph{wf.Graph}
		if wf.PublishedVersionID != nil && wf.PublishedRevision != wf.Revision {
			if v, err := s.Store.Version(r.Context(), *wf.PublishedVersionID); err == nil {
				graphs = append(graphs, v.Graph)
			}
		}
		var steps []string
		for _, g := range graphs {
			for _, n := range g.Nodes {
				if namesTable(reg, n, t.Name) && mentions(n.Params) && !contains(steps, n.Name) {
					steps = append(steps, n.Name)
				}
			}
		}
		if len(steps) > 0 {
			out.Workflows = append(out.Workflows, tableUse{ID: wf.ID, Name: wf.Name, Steps: steps})
		}
	}
	for _, a := range apps {
		if appNamesTable(a, t.Name, mentions) {
			out.Apps = append(out.Apps, tableUse{ID: a.ID, Name: a.Name})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// namesTable tells whether one of a step's settings that take a table has it.
func namesTable(reg *nodes.Registry, n domain.Node, table string) bool {
	if reg == nil {
		return false
	}
	node, ok := reg.Get(n.Type)
	if !ok {
		return false
	}
	for _, p := range node.Descriptor().Params {
		if v, _ := n.Params[p.Name].(string); p.Type == nodes.TTable && strings.EqualFold(strings.TrimSpace(v), table) {
			return true
		}
	}
	return false
}

func appNamesTable(a domain.App, table string, mentions func(map[string]any) bool) bool {
	for _, p := range a.Pages {
		for _, b := range p.AllBlocks() {
			if strings.EqualFold(propStr(b.Props, "table"), table) && mentions(b.Props) {
				return true
			}
		}
	}
	return false
}

// mentioned tells whether settings have a column's name in them, as a word of
// its own; with no column, whatever they have.
func mentioned(column string) func(map[string]any) bool {
	if column == "" {
		return func(map[string]any) bool { return true }
	}
	word := regexp.MustCompile(`(^|[^A-Za-z0-9_])` + regexp.QuoteMeta(column) + `($|[^A-Za-z0-9_])`)
	return func(settings map[string]any) bool {
		b, err := json.Marshal(settings)
		return err == nil && word.Match(b)
	}
}
