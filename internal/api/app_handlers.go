package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"llmflow/internal/auth"
	"llmflow/internal/domain"
	"llmflow/internal/userdata"
)

// Apps are pages of blocks bound to tables and workflows (domain.App). The
// workspace routes manage them; the /apps/{slug} routes serve them to the
// people who open them, signed in (internal apps) or not (public apps).
// A block only reads the table and columns its author bound to it, and a
// form only writes the fields it declares, so a public app exposes nothing
// else of the workspace.

// --- management --------------------------------------------------------------

func (s *Server) listApps(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListApps(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) getApp(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.App(r.Context(), wsID(r), chi.URLParam(r, "app"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) createApp(w http.ResponseWriter, r *http.Request) {
	var a domain.App
	if !decode(w, r, &a) {
		return
	}
	a.ID, a.WorkspaceID, a.CreatedBy = "", wsID(r), userFrom(r).ID
	out, err := s.Store.SaveApp(r.Context(), a)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "app.create", Target: out.ID, TargetName: out.Name, ProjectID: out.ProjectID,
		Details: map[string]any{"slug": out.Slug, "access": out.Access}})
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) saveApp(w http.ResponseWriter, r *http.Request) {
	cur, err := s.Store.App(r.Context(), wsID(r), chi.URLParam(r, "app"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var a domain.App
	if !decode(w, r, &a) {
		return
	}
	a.ID, a.WorkspaceID = cur.ID, cur.WorkspaceID
	out, err := s.Store.SaveApp(r.Context(), a)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	details := map[string]any{"slug": out.Slug}
	if out.Access != cur.Access {
		details["access"] = out.Access
	}
	s.auditEvent(r, domain.AuditEvent{Action: "app.update", Target: out.ID, TargetName: out.Name, ProjectID: out.ProjectID, Details: details})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deleteApp(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.App(r.Context(), wsID(r), chi.URLParam(r, "app"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Store.DeleteApp(r.Context(), a.WorkspaceID, a.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "app.delete", Target: a.ID, TargetName: a.Name, ProjectID: a.ProjectID})
	w.WriteHeader(http.StatusNoContent)
}

// --- serving -----------------------------------------------------------------

// openApp loads the app named in the URL and checks that the caller may use
// it: anyone for a public app, a member of its workspace for an internal one.
func (s *Server) openApp(w http.ResponseWriter, r *http.Request) (domain.App, domain.User, bool) {
	a, err := s.Store.AppBySlug(r.Context(), chi.URLParam(r, "slug"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "this app does not exist")
		return a, domain.User{}, false
	}
	if r.Method != http.MethodGet && r.Header.Get("X-Requested-With") != "llmflow" {
		writeError(w, http.StatusForbidden, "csrf", "missing X-Requested-With header")
		return a, domain.User{}, false
	}
	user, signed := s.optionalUser(r)
	if a.Access == domain.AppPublic {
		return a, user, true
	}
	if !signed {
		writeError(w, http.StatusUnauthorized, "unauthorized", "sign in to open this app")
		return a, user, false
	}
	role, err := s.Store.MemberRole(r.Context(), a.WorkspaceID, user.ID)
	if err != nil || !role.Can(domain.ActView) {
		writeError(w, http.StatusNotFound, "not_found", "this app does not exist")
		return a, user, false
	}
	return a, user, true
}

// optionalUser identifies the caller by session cookie or API key, if any.
func (s *Server) optionalUser(r *http.Request) (domain.User, bool) {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		u, k, err := s.Store.APIKeyUser(r.Context(), auth.HashToken(strings.TrimPrefix(h, "Bearer ")))
		return u, err == nil && k.Allows("api")
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		u, err := s.Store.SessionUser(r.Context(), auth.HashToken(c.Value))
		return u, err == nil
	}
	return domain.User{}, false
}

// publicApp is what the page needs to draw an app.
type publicApp struct {
	Name        string           `json:"name"`
	Slug        string           `json:"slug"`
	Description string           `json:"description,omitempty"`
	Access      string           `json:"access"`
	Theme       domain.AppTheme  `json:"theme"`
	Pages       []domain.AppPage `json:"pages"`
	CanEdit     bool             `json:"canEdit"`
	ID          string           `json:"id,omitempty"`
}

func (s *Server) serveApp(w http.ResponseWriter, r *http.Request) {
	a, user, ok := s.openApp(w, r)
	if !ok {
		return
	}
	out := publicApp{Name: a.Name, Slug: a.Slug, Description: a.Description, Access: a.Access, Theme: a.Theme, Pages: a.Pages}
	if user.ID != "" {
		if role, err := s.Store.MemberRole(r.Context(), a.WorkspaceID, user.ID); err == nil && role.Can(domain.ActEdit) {
			out.CanEdit, out.ID = true, a.ID
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// prop helpers read a block's settings, which arrive as loose JSON.
func propStr(p map[string]any, k string) string {
	v, _ := p[k].(string)
	return strings.TrimSpace(v)
}

func propInt(p map[string]any, k string, def, max int) int {
	n := def
	switch v := p[k].(type) {
	case float64:
		n = int(v)
	case int:
		n = v
	}
	if n < 1 {
		n = def
	}
	if n > max {
		n = max
	}
	return n
}

func propBool(p map[string]any, k string) bool { v, _ := p[k].(bool); return v }

func propList(p map[string]any, k string) []string {
	var out []string
	if s, ok := p[k].(string); ok { // "name, price"
		for _, x := range strings.Split(s, ",") {
			if x = strings.TrimSpace(x); x != "" {
				out = append(out, x)
			}
		}
		return out
	}
	if l, ok := p[k].([]any); ok {
		for _, x := range l {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	}
	return out
}

func propFilters(p map[string]any) []userdata.Filter {
	var fs []userdata.Filter
	if raw, ok := p["where"]; ok {
		b, _ := json.Marshal(raw)
		_ = json.Unmarshal(b, &fs)
	}
	return fs
}

func pickColumns(row userdata.Row, cols []string) userdata.Row {
	out := userdata.Row{"id": row["id"]}
	for _, c := range cols {
		out[c] = row[c]
	}
	return out
}

// blockData answers the data a block shows, read from the table it is bound to.
func (s *Server) blockData(w http.ResponseWriter, r *http.Request) {
	a, _, ok := s.openApp(w, r)
	if !ok {
		return
	}
	b, ok := a.Block(chi.URLParam(r, "block"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "this block does not exist")
		return
	}
	if b.Type == "video" {
		s.videoData(w, r, a, b)
		return
	}
	st, ok := s.tables(w)
	if !ok {
		return
	}
	out, err := blockData(r.Context(), st, a.WorkspaceID, b)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func blockData(ctx context.Context, st *userdata.Store, ws string, b domain.AppBlock) (map[string]any, error) {
	p := b.Props
	table := propStr(p, "table")
	if table == "" {
		return map[string]any{"empty": true}, nil
	}
	where := propFilters(p)
	sortCol := propStr(p, "sort")
	var sorts []userdata.Sort
	if sortCol != "" {
		sorts = []userdata.Sort{{Column: sortCol, Desc: propBool(p, "desc")}}
	}
	switch b.Type {
	case "stat":
		op := propStr(p, "op")
		col := propStr(p, "column")
		if op == "" || op == "latest" {
			if op == "" && col == "" {
				op = "count"
			} else {
				rows, _, err := st.Select(ctx, ws, table, userdata.Query{Where: where, Sort: []userdata.Sort{{Column: "id", Desc: true}}, Limit: 1})
				if err != nil {
					return nil, err
				}
				if len(rows) == 0 {
					return map[string]any{"value": nil}, nil
				}
				return map[string]any{"value": rows[0][col], "at": rows[0]["updated_at"]}, nil
			}
		}
		res, err := st.Aggregate(ctx, ws, table, op, col, "", where)
		if err != nil {
			return nil, err
		}
		var v any
		if len(res) > 0 {
			v = res[0]["value"]
		}
		return map[string]any{"value": v}, nil
	case "chart":
		x, y, op := propStr(p, "x"), propStr(p, "y"), propStr(p, "op")
		if x == "" {
			return nil, fmt.Errorf("choose the column for the horizontal axis")
		}
		if op != "" {
			res, err := st.Aggregate(ctx, ws, table, op, y, x, where)
			if err != nil {
				return nil, err
			}
			pts := make([]map[string]any, 0, len(res))
			for _, g := range res {
				pts = append(pts, map[string]any{"x": g["group"], "y": g["value"]})
			}
			return map[string]any{"points": pts}, nil
		}
		if y == "" {
			return nil, fmt.Errorf("choose the column for the vertical axis")
		}
		limit := propInt(p, "limit", 100, 1000)
		// The latest points, drawn oldest first.
		rows, _, err := st.Select(ctx, ws, table, userdata.Query{Where: where, Sort: []userdata.Sort{{Column: x, Desc: true}}, Limit: limit})
		if err != nil {
			return nil, err
		}
		pts := make([]map[string]any, 0, len(rows))
		for i := len(rows) - 1; i >= 0; i-- {
			pts = append(pts, map[string]any{"x": rows[i][x], "y": rows[i][y]})
		}
		return map[string]any{"points": pts}, nil
	case "table", "list":
		t, err := st.GetTable(ctx, ws, table)
		if err != nil {
			return nil, err
		}
		cols := propList(p, "columns")
		if b.Type == "list" {
			cols = nil
			for _, k := range []string{"titleColumn", "subtitle", "meta"} {
				if c := propStr(p, k); c != "" {
					cols = append(cols, c)
				}
			}
		}
		if len(cols) == 0 {
			for _, c := range t.Columns {
				cols = append(cols, c.Name)
			}
		}
		types := map[string]string{"id": "number", "created_at": "date", "updated_at": "date"}
		for _, c := range t.Columns {
			types[c.Name] = string(c.Type)
		}
		meta := make([]map[string]string, 0, len(cols))
		for _, c := range cols {
			if _, ok := types[c]; !ok {
				return nil, fmt.Errorf("table %s has no column %q", table, c)
			}
			meta = append(meta, map[string]string{"name": c, "type": types[c]})
		}
		if len(sorts) == 0 {
			sorts = []userdata.Sort{{Column: "id", Desc: true}}
		}
		rows, total, err := st.Select(ctx, ws, table, userdata.Query{Where: where, Sort: sorts, Limit: propInt(p, "limit", 50, 500)})
		if err != nil {
			return nil, err
		}
		list := make([]userdata.Row, 0, len(rows))
		for _, row := range rows {
			list = append(list, pickColumns(row, cols))
		}
		return map[string]any{"columns": meta, "rows": list, "total": total}, nil
	}
	return map[string]any{}, nil
}

// submitForm stores what a form block received in its table and/or hands it
// to its workflow. Only the fields the form declares are kept.
func (s *Server) submitForm(w http.ResponseWriter, r *http.Request) {
	a, user, ok := s.openApp(w, r)
	if !ok {
		return
	}
	b, ok := a.Block(chi.URLParam(r, "block"))
	if !ok || b.Type != "form" {
		writeError(w, http.StatusNotFound, "not_found", "this form does not exist")
		return
	}
	if !s.appLimiter.allow(a.ID + "|" + clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many submissions; try again in a minute")
		return
	}
	var in struct {
		Values map[string]any `json:"values"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid", "send the form values as JSON")
		return
	}
	values := map[string]any{}
	for _, f := range formFields(b.Props) {
		v, ok := in.Values[f.Column]
		if s, isStr := v.(string); isStr {
			v = strings.TrimSpace(s)
			if len(s) > 10000 {
				writeError(w, http.StatusBadRequest, "invalid", fmt.Sprintf("%s is too long", f.Label))
				return
			}
		}
		empty := !ok || v == nil || v == ""
		if empty && f.Required {
			writeError(w, http.StatusBadRequest, "invalid", fmt.Sprintf("fill in %s", f.Label))
			return
		}
		if !empty {
			values[f.Column] = v
		}
	}
	if len(values) == 0 {
		writeError(w, http.StatusBadRequest, "invalid", "the form is empty")
		return
	}
	table, wf := propStr(b.Props, "table"), propStr(b.Props, "workflow")
	if table == "" && wf == "" {
		writeError(w, http.StatusBadRequest, "invalid", "this form is not connected to a table or a workflow yet")
		return
	}
	if table != "" {
		st, ok := s.tables(w)
		if !ok {
			return
		}
		rows := []map[string]any{values}
		if _, err := st.EnsureTable(r.Context(), a.WorkspaceID, table, rows, true, true); err != nil {
			s.tableFail(w, r, err)
			return
		}
		if _, err := st.Insert(r.Context(), a.WorkspaceID, table, rows); err != nil {
			s.tableFail(w, r, err)
			return
		}
	}
	var output []domain.Item
	if wf != "" {
		item := domain.Item{"app": a.Slug, "form": b.ID}
		for k, v := range values {
			item[k] = v
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		out, err := s.Engine.CallFromApp(ctx, a.WorkspaceID, wf, user.ID, []domain.Item{item})
		if err != nil {
			writeError(w, http.StatusBadGateway, "workflow_failed", err.Error())
			return
		}
		output = out
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": propStr(b.Props, "success"), "output": firstText(output)})
}

// pressButton runs the workflow a button block is bound to.
func (s *Server) pressButton(w http.ResponseWriter, r *http.Request) {
	a, user, ok := s.openApp(w, r)
	if !ok {
		return
	}
	b, ok := a.Block(chi.URLParam(r, "block"))
	if !ok || b.Type != "button" {
		writeError(w, http.StatusNotFound, "not_found", "this button does not exist")
		return
	}
	wf := propStr(b.Props, "workflow")
	if wf == "" {
		writeError(w, http.StatusBadRequest, "invalid", "this button is not connected to a workflow yet")
		return
	}
	if !s.appLimiter.allow(a.ID + "|" + clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests; try again in a minute")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	out, err := s.Engine.CallFromApp(ctx, a.WorkspaceID, wf, user.ID, []domain.Item{{"app": a.Slug, "button": b.ID}})
	if err != nil {
		writeError(w, http.StatusBadGateway, "workflow_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": propStr(b.Props, "success"), "output": firstText(out)})
}

// firstText is what a workflow answers to the person: the "message" (or
// "text") field of its first output item, if there is one.
func firstText(items []domain.Item) string {
	if len(items) == 0 {
		return ""
	}
	for _, k := range []string{"message", "text"} {
		if s, ok := items[0][k].(string); ok {
			return s
		}
	}
	return ""
}

type formField struct {
	Column   string `json:"column"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

func formFields(p map[string]any) []formField {
	var fs []formField
	b, _ := json.Marshal(p["fields"])
	_ = json.Unmarshal(b, &fs)
	out := fs[:0]
	for _, f := range fs {
		if userdata.ValidName(f.Column) == nil {
			if f.Label == "" {
				f.Label = f.Column
			}
			out = append(out, f)
		}
	}
	return out
}

// rateLimiter allows a few requests per key each minute; it keeps public
// forms and buttons from being flooded.
type rateLimiter struct {
	mu    sync.Mutex
	limit int
	hits  map[string][]time.Time
}

func newRateLimiter(perMinute int) *rateLimiter {
	return &rateLimiter{limit: perMinute, hits: map[string][]time.Time{}}
}

func (l *rateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cut := now.Add(-time.Minute)
	if len(l.hits) > 10000 {
		for k, ts := range l.hits {
			if len(ts) == 0 || ts[len(ts)-1].Before(cut) {
				delete(l.hits, k)
			}
		}
	}
	ts := l.hits[key]
	i := 0
	for i < len(ts) && ts[i].Before(cut) {
		i++
	}
	ts = ts[i:]
	if len(ts) >= l.limit {
		l.hits[key] = ts
		return false
	}
	l.hits[key] = append(ts, now)
	return true
}
