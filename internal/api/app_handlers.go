package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/auth"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/routing"
	"capivaraflow/internal/userdata"
)

// Apps are pages of blocks bound to tables and workflows (domain.App). The
// workspace routes manage them; the /apps/{app} routes (by id) serve them to the
// people who open them, signed in (internal apps) or not (public apps).
// A block only reads the table and columns its author bound to it, and a
// form only writes the fields it declares, so a public app exposes nothing
// else of the workspace.

// --- management --------------------------------------------------------------

// listApps lists the workspace's apps; ?project= keeps those of one project
// (id or name), or of none with ?project=none.
func (s *Server) listApps(w http.ResponseWriter, r *http.Request) {
	project, all, err := s.projectFilter(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := s.Store.ListApps(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, inProject(list, project, all, func(x domain.App) string { return x.ProjectID }))
}

func (s *Server) getApp(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.App(r.Context(), wsID(r), chi.URLParam(r, "app"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, appAt{App: a, URL: s.appURL(r, a.ID)})
}

func (s *Server) createApp(w http.ResponseWriter, r *http.Request) {
	var a domain.App
	if !decode(w, r, &a) {
		return
	}
	a.ID, a.WorkspaceID, a.CreatedBy = "", wsID(r), userFrom(r).ID
	if err := s.checkProjectID(r, a.ProjectID); err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.Store.SaveApp(revisionCtx(r.Context(), r, ""), a)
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
	if err := s.checkProjectID(r, a.ProjectID); err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.Store.SaveApp(revisionCtx(r.Context(), r, ""), a)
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
// it: anyone for a public app, a member of its workspace for an internal
// one, and for a restricted one a member or the holder of a personal link.
// Who may not edit it gets it without what its author hid on every screen.
func (s *Server) openApp(w http.ResponseWriter, r *http.Request) (domain.App, opener, bool) {
	a, err := s.Store.AppByID(r.Context(), chi.URLParam(r, "app"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "this app does not exist")
		return a, opener{}, false
	}
	if r.Method != http.MethodGet && r.Header.Get("X-Requested-With") != "capivaraflow" {
		writeError(w, http.StatusForbidden, "csrf", "missing X-Requested-With header")
		return a, opener{}, false
	}
	user, signed, readOnly := s.optionalUser(r)
	if readOnly && r.Method != http.MethodGet && r.Method != http.MethodHead {
		// A read-only key never writes, through app routes either (rows,
		// forms and buttons), whatever the app's access.
		writeError(w, http.StatusForbidden, "read_only", "this API key is read-only")
		return a, opener{}, false
	}
	who := opener{User: user}
	if signed {
		if role, err := s.Store.MemberRole(r.Context(), a.WorkspaceID, user.ID); err == nil {
			who.role = role
		}
	}
	switch {
	case a.Access == domain.AppPublic || who.member():
	case a.Access == domain.AppRestricted:
		if !s.hasAppLink(r, a) {
			// 403, not 401: the page shows what is missing instead of the
			// sign-in form, which would not let this visitor in.
			writeError(w, http.StatusForbidden, "app_link", "this app opens with a personal link; ask whoever shared it with you")
			return a, opener{}, false
		}
		// A visitor, whoever else they are signed in as: only the app's
		// members act as members.
		who = opener{}
	case !signed:
		writeError(w, http.StatusUnauthorized, "unauthorized", "sign in to open this app")
		return a, who, false
	default:
		writeError(w, http.StatusNotFound, "not_found", "this app does not exist")
		return a, who, false
	}
	if !who.edits() {
		a = forVisitors(a)
	}
	return a, who, true
}

// hasAppLink tells whether the request comes with a personal link to the app.
func (s *Server) hasAppLink(r *http.Request, a domain.App) bool {
	c, err := r.Cookie(appLinkCookie(a.ID))
	if err != nil {
		return false
	}
	_, err = s.Store.AppLinkByToken(r.Context(), a.ID, auth.HashToken(c.Value))
	return err == nil
}

// optionalUser identifies the caller by session cookie or API key, if any.
// readOnly reports a read-only API key, which may only read.
func (s *Server) optionalUser(r *http.Request) (u domain.User, signed, readOnly bool) {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		u, k, err := s.Store.APIKeyUser(r.Context(), auth.HashToken(strings.TrimPrefix(h, "Bearer ")))
		if err != nil {
			return domain.User{}, false, false
		}
		return u, k.Allows("api"), k.ReadOnly
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		u, err := s.Store.SessionUser(r.Context(), auth.HashToken(c.Value))
		return u, err == nil, false
	}
	return domain.User{}, false, false
}

// publicApp is what the page needs to draw an app.
type publicApp struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Icon        string          `json:"icon,omitempty"`
	Theme       domain.AppTheme `json:"theme"`
	// Pages are the app's own for who may edit it (CanEdit), and what the
	// page is drawn from for everybody else (visitorPage).
	Pages   any  `json:"pages"`
	CanEdit bool `json:"canEdit"`
	// SignedIn: a member opened it with their account, so the page offers to
	// sign out (at an address of its own nothing else does).
	SignedIn bool `json:"signedIn"`
}

func (s *Server) serveApp(w http.ResponseWriter, r *http.Request) {
	a, who, ok := s.openApp(w, r)
	if !ok {
		return
	}
	out := publicApp{ID: a.ID, Name: a.Name, Description: a.Description, Icon: a.Icon, Theme: a.Theme, Pages: any(a.Pages),
		CanEdit: who.edits(), SignedIn: who.ID != ""}
	if !who.edits() {
		out.Pages = visitorPages(a)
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
	a, who, ok := s.openApp(w, r)
	if !ok {
		return
	}
	b, page, ok := a.Block(chi.URLParam(r, "block"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "this block does not exist")
		return
	}
	if b.Type == "video" {
		s.videoData(w, r, a, who, b)
		return
	}
	s.answerBlock(w, r, a, who, b, page)
}

// answerBlock writes what a block shows of its table, narrowed by the
// filters of its page.
func (s *Server) answerBlock(w http.ResponseWriter, r *http.Request, a domain.App, who opener, b domain.AppBlock, page domain.AppPage) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	out, err := blockData(r.Context(), st, a.WorkspaceID, b, pageFilters(r, st, a.WorkspaceID, page, propStr(b.Props, "table")))
	if err != nil {
		s.blockFailed(w, r, a, who, err)
		return
	}
	// What this person may change in an editable table: the page draws the
	// controls from it, and the row handlers check it again.
	if b.Type == "table" && who.member() {
		if can := rowRights(b); len(can) > 0 {
			out["can"] = can
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// previewApp answers what a page that is not the saved one shows: the editor
// sends each block as it is on the screen, with its page's filters ({block,
// filters}, and what was chosen in them in the address, as for a visitor), or
// a filter, for its choices ({filter}). It reads what any member may read of
// the workspace's tables, and changes nothing.
func (s *Server) previewApp(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.App(r.Context(), wsID(r), chi.URLParam(r, "app"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	who := opener{User: userFrom(r), role: domain.RoleViewer}
	var in struct {
		Block   *domain.AppBlock   `json:"block"`
		Filters []domain.AppFilter `json:"filters"`
		Filter  *domain.AppFilter  `json:"filter"`
	}
	if !decode(w, r, &in) {
		return
	}
	switch {
	case in.Filter != nil:
		s.answerChoices(w, r, a, who, *in.Filter)
	case in.Block == nil:
		s.fail(w, r, domain.Invalid("block", "send the block to show, or a filter for its choices"))
	case in.Block.Type == "video":
		s.fail(w, r, domain.Invalid("block", "a video plays from the saved app"))
	default:
		s.answerBlock(w, r, a, who, *in.Block, domain.AppPage{Filters: in.Filters})
	}
}

// pageFilters turns the values a visitor chose in the page's filters into
// conditions for one table. A filter only counts for a table that has its
// column, and a visitor can only choose what the author declared: a period
// from the list, one of a select's choices, a search on that one column.
func pageFilters(r *http.Request, st *userdata.Store, ws string, page domain.AppPage, table string) []userdata.Filter {
	if table == "" || len(page.Filters) == 0 {
		return nil
	}
	t, err := st.GetTable(r.Context(), ws, table)
	if err != nil {
		return nil
	}
	types := map[string]userdata.ColumnType{"created_at": userdata.Date, "updated_at": userdata.Date}
	for _, c := range t.Columns {
		types[c.Name] = c.Type
	}
	var out []userdata.Filter
	for _, f := range page.Filters {
		typ, ok := types[f.Column]
		if !ok {
			continue
		}
		q := r.URL.Query()
		v := strings.TrimSpace(q.Get("f." + f.ID))
		// Until the visitor chooses. "All" is a choice too, and comes empty.
		if v == "" && (f.Kind == "period" || !q.Has("f."+f.ID)) {
			v = f.Default
		}
		if v == "" {
			continue
		}
		switch f.Kind {
		case "period":
			if from, ok := periodStart(v, visitorNow(r)); ok && typ == userdata.Date {
				out = append(out, userdata.Filter{Column: f.Column, Op: "gte", Value: from.Format(time.RFC3339)})
			}
		case "select":
			if len(f.Options) > 0 && !slices.Contains(f.Options, v) {
				continue
			}
			out = append(out, userdata.Filter{Column: f.Column, Op: "eq", Value: v})
		case "search":
			if len(v) > 100 {
				v = v[:100]
			}
			out = append(out, userdata.Filter{Column: f.Column, Op: "contains", Value: v})
		}
	}
	return out
}

// visitorNow is the time on the clock of whoever looks at the page, whose
// browser says its time zone (?tz=): their day may have begun hours before or
// after the server's. Without one it is the server's clock.
func visitorNow(r *http.Request) time.Time {
	now := time.Now()
	if tz := r.URL.Query().Get("tz"); tz != "" && len(tz) <= 64 {
		if loc, err := time.LoadLocation(tz); err == nil {
			return now.In(loc)
		}
	}
	return now
}

// periodStart is where a period filter's value begins ("all" has no start).
func periodStart(v string, now time.Time) (time.Time, bool) {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch v {
	case "today":
		return day, true
	case "week": // Monday, as in the steps and the formulas
		return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7)), true
	case "month":
		return day.AddDate(0, 0, 1-day.Day()), true
	case "7d":
		return day.AddDate(0, 0, -6), true
	case "30d":
		return day.AddDate(0, 0, -29), true
	case "90d":
		return day.AddDate(0, 0, -89), true
	case "year":
		return time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location()), true
	}
	return time.Time{}, false
}

// filterOptions answers the choices of a select filter.
func (s *Server) filterOptions(w http.ResponseWriter, r *http.Request) {
	a, who, ok := s.openApp(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "filter")
	for _, p := range a.Pages {
		for _, f := range p.Filters {
			if f.ID == id {
				s.answerChoices(w, r, a, who, f)
				return
			}
		}
	}
	writeError(w, http.StatusNotFound, "not_found", "this filter does not exist")
}

// answerChoices writes the choices of a select filter: the ones its author
// gave or, read from a table, the distinct values of its column.
func (s *Server) answerChoices(w http.ResponseWriter, r *http.Request, a domain.App, who opener, f domain.AppFilter) {
	if len(f.Options) > 0 || f.Kind != "select" || f.Table == "" || f.Column == "" {
		writeJSON(w, http.StatusOK, map[string]any{"options": f.Options})
		return
	}
	st, ok := s.tables(w)
	if !ok {
		return
	}
	res, err := st.Aggregate(r.Context(), a.WorkspaceID, f.Table, "count", "", f.Column, nil)
	if err != nil {
		s.blockFailed(w, r, a, who, err)
		return
	}
	opts := []string{}
	for _, g := range res {
		if g["group"] != nil && fmt.Sprint(g["group"]) != "" && len(opts) < 200 {
			opts = append(opts, fmt.Sprint(g["group"]))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": opts})
}

func blockData(ctx context.Context, st *userdata.Store, ws string, b domain.AppBlock, extra []userdata.Filter) (map[string]any, error) {
	p := b.Props
	table := propStr(p, "table")
	if table == "" {
		return map[string]any{"empty": true}, nil
	}
	where := append(propFilters(p), extra...)
	sortCol := propStr(p, "sort")
	var sorts []userdata.Sort
	if sortCol != "" {
		sorts = []userdata.Sort{{Column: sortCol, Desc: propBool(p, "desc")}}
	}
	switch b.Type {
	case "stat", "gauge":
		op := propStr(p, "op")
		col := propStr(p, "column")
		// spark: the column's latest values, oldest first, for the small line
		// under a number.
		spark := func(out map[string]any) (map[string]any, error) {
			if b.Type != "stat" || !propBool(p, "spark") || col == "" {
				return out, nil
			}
			rows, _, err := st.Select(ctx, ws, table, userdata.Query{Where: where, Sort: []userdata.Sort{{Column: "id", Desc: true}}, Limit: 40})
			if err != nil {
				return nil, err
			}
			vals := make([]any, 0, len(rows))
			for i := len(rows) - 1; i >= 0; i-- {
				vals = append(vals, rows[i][col])
			}
			out["spark"] = vals
			return out, nil
		}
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
				return spark(map[string]any{"value": rows[0][col], "at": rows[0]["updated_at"]})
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
		return spark(map[string]any{"value": v})
	case "chart":
		x, y, op := propStr(p, "x"), propStr(p, "y"), propStr(p, "op")
		if x == "" {
			return nil, fmt.Errorf("choose the column for the horizontal axis")
		}
		// series: one line or bar colour per value of another column.
		if by := propStr(p, "series"); by != "" && propStr(p, "kind") != "pie" {
			if op == "" {
				op = "sum"
				if y == "" {
					op = "count"
				}
			}
			res, err := st.AggregateSeries(ctx, ws, table, op, y, x, by, where)
			if err != nil {
				return nil, err
			}
			names := []string{}
			pts := make([]map[string]any, 0, len(res))
			for _, g := range res {
				name := fmt.Sprint(g["series"])
				if g["series"] == nil || name == "" {
					name = "—"
				}
				if !slices.Contains(names, name) {
					if len(names) == 8 { // more would not be readable
						continue
					}
					names = append(names, name)
				}
				pts = append(pts, map[string]any{"x": g["group"], "y": g["value"], "s": name})
			}
			return map[string]any{"points": pts, "series": names}, nil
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
		var cols []string
		titles := map[string]string{}
		for _, c := range b.ShownColumns() {
			cols, titles[c.Column] = append(cols, c.Column), c.Label
		}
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
			col := map[string]string{"name": c, "type": types[c]}
			if titles[c] != "" {
				col["title"] = titles[c]
			}
			meta = append(meta, col)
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
	a, who, ok := s.openApp(w, r)
	if !ok {
		return
	}
	b, _, ok := a.Block(chi.URLParam(r, "block"))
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
		if !empty && f.Type == "select" && !slices.Contains(f.Options, fmt.Sprint(v)) {
			writeError(w, http.StatusBadRequest, "invalid", fmt.Sprintf("choose one of the answers of %s", f.Label))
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
		// What was sent is kept even when the person leaves at once.
		ctx := context.WithoutCancel(r.Context())
		if _, err := st.EnsureTableAt(ctx, a.WorkspaceID, table, rows, true, true, userdata.Place{ProjectID: a.ProjectID}); err != nil {
			s.blockFailed(w, r, a, who, err)
			return
		}
		if _, err := st.Insert(ctx, a.WorkspaceID, table, rows); err != nil {
			s.blockFailed(w, r, a, who, err)
			return
		}
	}
	if wf == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": propStr(b.Props, "success"), "output": ""})
		return
	}
	item := domain.Item{"app": a.Slug, "form": b.ID}
	for k, v := range values {
		item[k] = v
	}
	s.runForApp(w, r, a, who, b, wf, item)
}

// appWait is how long the page of an app waits for the workflow behind a
// form or a button. The workflow does not end with it.
const appWait = 2 * time.Minute

// runForApp runs the workflow behind a form or a button and answers the
// person who is waiting: with what it gave, or that it goes on without them
// ("running") when it takes longer or waits for somebody else.
func (s *Server) runForApp(w http.ResponseWriter, r *http.Request, a domain.App, who opener, b domain.AppBlock, workflow string, item domain.Item) {
	ctx, cancel := context.WithTimeout(r.Context(), appWait)
	defer cancel()
	run, err := s.Engine.RunFromApp(ctx, a.WorkspaceID, workflow, who.ID, item)
	if err != nil {
		s.appWorkflowFailed(w, a, who, err)
		return
	}
	status := http.StatusOK
	if !run.Ended {
		status = http.StatusAccepted
	}
	writeJSON(w, status, map[string]any{"ok": true, "message": propStr(b.Props, "success"), "output": firstText(run.Output), "running": !run.Ended})
}

// pressButton runs the workflow a button block is bound to.
func (s *Server) pressButton(w http.ResponseWriter, r *http.Request) {
	a, who, ok := s.openApp(w, r)
	if !ok {
		return
	}
	b, _, ok := a.Block(chi.URLParam(r, "block"))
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
	s.runForApp(w, r, a, who, b, wf, domain.Item{"app": a.Slug, "button": b.ID})
}

// appWorkflowFailed answers when the workflow behind a form or a button
// failed. A member reads why; a visitor reads only that it failed, since the
// error may name steps, addresses or data of the workspace (the execution
// keeps the reason for its members).
func (s *Server) appWorkflowFailed(w http.ResponseWriter, a domain.App, who opener, err error) {
	msg := err.Error()
	if !who.member() {
		s.Log.Warn("app workflow failed for a visitor", "app", a.ID, "error", err)
		msg = "this could not be done now; try again later"
	}
	writeError(w, http.StatusBadGateway, "workflow_failed", msg)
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
	// Choices are the answers of a "select" field: a list, or text with one
	// per line. Options are those answers, read.
	Choices any      `json:"options"`
	Options []string `json:"-"`
}

func formFields(p map[string]any) []formField {
	var fs []formField
	b, _ := json.Marshal(p["fields"])
	_ = json.Unmarshal(b, &fs)
	out := fs[:0]
	for _, f := range fs {
		if userdata.ValidName(f.Column) == nil {
			f.Options = core.Choices(f.Choices)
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

// --- personal links to a restricted app ---------------------------------------

// appLinkCookie names the cookie that keeps a visitor's personal link to an
// app, one per app so links to several apps live side by side.
func appLinkCookie(appID string) string { return routing.AppLinkCookie + appID }

func (s *Server) listAppLinks(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.App(r.Context(), wsID(r), chi.URLParam(r, "app"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	links, err := s.Store.AppLinks(r.Context(), a.WorkspaceID, a.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, links)
}

// createAppLink makes a link for one person. The key is in the answer and
// nowhere else afterwards.
func (s *Server) createAppLink(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.App(r.Context(), wsID(r), chi.URLParam(r, "app"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var in struct {
		Label string `json:"label"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Label = strings.TrimSpace(in.Label)
	if in.Label == "" || len(in.Label) > 200 {
		s.fail(w, r, domain.Invalid("label", "say who the link is for (up to 200 characters)"))
		return
	}
	token, hash, err := auth.NewToken("app_")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	link, err := s.Store.CreateAppLink(r.Context(), a.WorkspaceID, a.ID, hash, in.Label, userFrom(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "app.link.create", Target: a.ID, TargetName: a.Name, ProjectID: a.ProjectID, Details: map[string]any{"label": link.Label}})
	// The key travels after the #, which browsers keep to themselves: it is
	// in no request line, log or Referer. The link leads to the app's own
	// domain when it has one (url), and else to its page on this server (path).
	out := map[string]any{"link": link, "key": token, "path": "/apps/" + a.ID + "#key=" + token}
	if at := s.appURL(r, a.ID); at != "" {
		if u, err := url.Parse(at); err == nil && u.Path == "" {
			at += "/"
		}
		out["url"] = at + "#key=" + token
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) deleteAppLink(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.App(r.Context(), wsID(r), chi.URLParam(r, "app"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Store.DeleteAppLink(r.Context(), a.WorkspaceID, a.ID, chi.URLParam(r, "link")); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "app.link.delete", Target: a.ID, TargetName: a.Name, ProjectID: a.ProjectID})
	w.WriteHeader(http.StatusNoContent)
}

// enterApp trades the key of a personal link for a cookie on this address,
// so the visitor keeps the app open on this device without the link.
func (s *Server) enterApp(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Requested-With") != "capivaraflow" {
		writeError(w, http.StatusForbidden, "csrf", "missing X-Requested-With header")
		return
	}
	var in struct {
		Key string `json:"key"`
	}
	if !decode(w, r, &in) {
		return
	}
	a, err := s.Store.AppByID(r.Context(), chi.URLParam(r, "app"))
	if err == nil && a.Access == domain.AppRestricted {
		_, err = s.Store.AppLinkByToken(r.Context(), a.ID, auth.HashToken(in.Key))
	} else if err == nil {
		err = domain.ErrNotFound
	}
	if err != nil {
		// The same answer whether the app, the link or the access is wrong.
		writeError(w, http.StatusForbidden, "app_link", "this link does not open the app any more; ask for a new one")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: appLinkCookie(a.ID), Value: in.Key, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true,
		Secure: s.secureRequest(r), SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}
