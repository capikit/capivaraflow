package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/userdata"
)

// An editable table block lets the people who use an app change its rows in
// place. The author turns on each right (edit, add, remove) in the block.
// Only a signed-in member of the app's workspace gets them: a visitor of a
// public app always sees the table read-only, whatever the block says. A
// change reaches only the block's own table, its own columns, and rows its
// conditions show.

// rowRights lists what a table block's author allows: edit, add, remove.
func rowRights(b domain.AppBlock) []string {
	var out []string
	for _, k := range []string{"edit", "add", "remove"} {
		if propBool(b.Props, k) {
			out = append(out, k)
		}
	}
	return out
}

// mayEditRows tells whether the caller is a member of the app's workspace.
func (s *Server) mayEditRows(r *http.Request, a domain.App, user domain.User) bool {
	if user.ID == "" {
		return false
	}
	role, err := s.Store.MemberRole(r.Context(), a.WorkspaceID, user.ID)
	return err == nil && role.Can(domain.ActView)
}

// rowBlock opens the editable table block of the request and checks the
// right it needs. It answers the request itself when something is missing.
func (s *Server) rowBlock(w http.ResponseWriter, r *http.Request, right string) (domain.App, domain.AppBlock, *userdata.Store, bool) {
	a, user, ok := s.openApp(w, r)
	if !ok {
		return a, domain.AppBlock{}, nil, false
	}
	b, _, found := a.Block(chi.URLParam(r, "block"))
	if !found || b.Type != "table" || propStr(b.Props, "table") == "" {
		writeError(w, http.StatusNotFound, "not_found", "this table does not exist")
		return a, b, nil, false
	}
	if !propBool(b.Props, right) {
		writeError(w, http.StatusForbidden, "forbidden", "this table does not allow that")
		return a, b, nil, false
	}
	if !s.mayEditRows(r, a, user) {
		writeError(w, http.StatusForbidden, "forbidden", "sign in as a member of this workspace to change the table")
		return a, b, nil, false
	}
	st, ok := s.tables(w)
	return a, b, st, ok
}

// rowValues reads {values} and keeps only the block's own columns.
func (s *Server) rowValues(w http.ResponseWriter, r *http.Request, st *userdata.Store, a domain.App, b domain.AppBlock) (map[string]any, bool) {
	var in struct {
		Values map[string]any `json:"values"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid", "send the values as JSON: {\"values\": {...}}")
		return nil, false
	}
	t, err := st.GetTable(r.Context(), a.WorkspaceID, propStr(b.Props, "table"))
	if err != nil {
		s.tableFail(w, r, err)
		return nil, false
	}
	shown := propList(b.Props, "columns")
	allowed := map[string]bool{}
	for _, c := range t.Columns {
		if len(shown) == 0 {
			allowed[c.Name] = true
		}
	}
	for _, c := range shown {
		allowed[c] = true
	}
	for _, c := range []string{"id", "created_at", "updated_at"} {
		delete(allowed, c)
	}
	values := map[string]any{}
	for k, v := range in.Values {
		if !allowed[k] {
			writeError(w, http.StatusBadRequest, "invalid", fmt.Sprintf("the column %q cannot be changed here", k))
			return nil, false
		}
		if str, ok := v.(string); ok {
			if len(str) > 10000 {
				writeError(w, http.StatusBadRequest, "invalid", k+" is too long")
				return nil, false
			}
			v = strings.TrimSpace(str)
		}
		values[k] = v
	}
	if len(values) == 0 {
		writeError(w, http.StatusBadRequest, "invalid", "nothing to save")
		return nil, false
	}
	return values, true
}

// shownRow finds the row of the request among the rows the block shows: its
// own conditions apply, so a block over "open orders" never reaches a closed
// one.
func (s *Server) shownRow(w http.ResponseWriter, r *http.Request, st *userdata.Store, a domain.App, b domain.AppBlock) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "row"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "not_found", "this row does not exist")
		return 0, false
	}
	where := append(propFilters(b.Props), userdata.Filter{Column: "id", Op: "eq", Value: id})
	rows, _, err := st.Select(r.Context(), a.WorkspaceID, propStr(b.Props, "table"), userdata.Query{Where: where, Limit: 1})
	if err != nil {
		s.tableFail(w, r, err)
		return 0, false
	}
	if len(rows) == 0 {
		writeError(w, http.StatusNotFound, "not_found", "this row does not exist")
		return 0, false
	}
	return id, true
}

// matchesBlock says whether a row passes the block's conditions, so the
// page can tell the person when what they saved is no longer listed.
func matchesBlock(ctx context.Context, st *userdata.Store, a domain.App, b domain.AppBlock, id any) bool {
	where := append(propFilters(b.Props), userdata.Filter{Column: "id", Op: "eq", Value: id})
	rows, _, err := st.Select(ctx, a.WorkspaceID, propStr(b.Props, "table"), userdata.Query{Where: where, Limit: 1})
	return err == nil && len(rows) > 0
}

func (s *Server) addBlockRow(w http.ResponseWriter, r *http.Request) {
	a, b, st, ok := s.rowBlock(w, r, "add")
	if !ok {
		return
	}
	values, ok := s.rowValues(w, r, st, a, b)
	if !ok {
		return
	}
	rows, err := st.Insert(r.Context(), a.WorkspaceID, propStr(b.Props, "table"), []map[string]any{values})
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	// Only the id goes back: the row has columns the block does not show.
	var id any
	if len(rows) > 0 {
		id = rows[0]["id"]
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "shown": matchesBlock(r.Context(), st, a, b, id)})
}

func (s *Server) editBlockRow(w http.ResponseWriter, r *http.Request) {
	a, b, st, ok := s.rowBlock(w, r, "edit")
	if !ok {
		return
	}
	id, ok := s.shownRow(w, r, st, a, b)
	if !ok {
		return
	}
	values, ok := s.rowValues(w, r, st, a, b)
	if !ok {
		return
	}
	if _, err := st.Update(r.Context(), a.WorkspaceID, propStr(b.Props, "table"), id, values); err != nil {
		s.tableFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "shown": matchesBlock(r.Context(), st, a, b, id)})
}

func (s *Server) deleteBlockRow(w http.ResponseWriter, r *http.Request) {
	a, b, st, ok := s.rowBlock(w, r, "remove")
	if !ok {
		return
	}
	id, ok := s.shownRow(w, r, st, a, b)
	if !ok {
		return
	}
	if _, err := st.Delete(r.Context(), a.WorkspaceID, propStr(b.Props, "table"), []userdata.Filter{{Column: "id", Op: "eq", Value: id}}, false); err != nil {
		s.tableFail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
