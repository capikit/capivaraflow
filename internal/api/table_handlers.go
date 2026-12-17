package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/userdata"
)

// Tables are the workspace's own data, kept in its user-data file (package
// userdata), never in capivaraflow's database.

func (s *Server) tables(w http.ResponseWriter) (*userdata.Store, bool) {
	if s.UserData == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "tables are not available on this server")
		return nil, false
	}
	return s.UserData, true
}

// tableFail answers with the table error: user data errors explain the
// problem (unknown column, bad value), so they are shown as they are.
func (s *Server) tableFail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, userdata.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domain.ErrForbidden), errors.Is(err, domain.ErrUnauthorized):
		s.fail(w, r, err)
	default:
		writeError(w, http.StatusBadRequest, "invalid", err.Error())
	}
}

// listTables lists the workspace's tables; ?project= keeps those of one
// project (its id or name), or of none with ?project=none.
func (s *Server) listTables(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	filter, all := "", true
	if want := strings.TrimSpace(r.URL.Query().Get("project")); want != "" {
		all = false
		if want != "none" {
			p, err := s.projectRef(r.Context(), wsID(r), want)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			filter = p.ID
		}
	}
	list, err := st.ListTables(r.Context(), wsID(r))
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	out := []userdata.Table{}
	for _, t := range list {
		if all || t.ProjectID == filter {
			out = append(out, t)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// projectRef finds a project of the workspace by id or name.
func (s *Server) projectRef(ctx context.Context, ws, ref string) (domain.Project, error) {
	if p, err := s.Store.Project(ctx, ws, ref); err == nil {
		return p, nil
	}
	list, err := s.Store.ListProjects(ctx, ws)
	if err != nil {
		return domain.Project{}, err
	}
	for _, p := range list {
		if strings.EqualFold(p.Name, ref) {
			return p.Project, nil
		}
	}
	return domain.Project{}, domain.Invalid("project", fmt.Sprintf("no project %q in this workspace", ref))
}

// tablePlace checks where a table goes: a project of this workspace (or
// none) and a folder of that project (or its root).
func (s *Server) tablePlace(ctx context.Context, ws string, at userdata.Place) (userdata.Place, error) {
	at.ProjectID, at.FolderID = strings.TrimSpace(at.ProjectID), strings.TrimSpace(at.FolderID)
	if at.ProjectID == "" {
		if at.FolderID != "" {
			return at, domain.Invalid("folderId", "a folder needs its project (projectId)")
		}
		return at, nil
	}
	if _, err := s.Store.Project(ctx, ws, at.ProjectID); err != nil {
		return at, domain.Invalid("projectId", "unknown project")
	}
	if at.FolderID != "" {
		if _, err := s.Store.Folder(ctx, at.ProjectID, at.FolderID); err != nil {
			return at, domain.Invalid("folderId", "unknown folder in this project")
		}
	}
	return at, nil
}

// tablesIn counts the tables placed in a project, or in one of its folders
// when folderID is set. Projects and folders that hold tables are not
// deleted, the same as with workflows.
func (s *Server) tablesIn(ctx context.Context, ws, projectID, folderID string) (int, error) {
	if s.UserData == nil {
		return 0, nil
	}
	list, err := s.UserData.ListTables(ctx, ws)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range list {
		if t.ProjectID == projectID && (folderID == "" || t.FolderID == folderID) {
			n++
		}
	}
	return n, nil
}

type tableInput struct {
	Name      string            `json:"name"`
	Columns   []userdata.Column `json:"columns"`
	ProjectID string            `json:"projectId"`
	FolderID  string            `json:"folderId"`
}

func (s *Server) createTable(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	var in tableInput
	if !decode(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if userdata.ValidName(name) != nil {
		name = userdata.Slug(name)
	}
	at, err := s.tablePlace(r.Context(), wsID(r), userdata.Place{ProjectID: in.ProjectID, FolderID: in.FolderID})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	t, err := st.CreateTableAt(r.Context(), wsID(r), name, in.Columns, at)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "table.create", Target: t.Name, TargetName: t.Name, ProjectID: t.ProjectID})
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) getTable(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	t, err := st.GetTable(r.Context(), wsID(r), chi.URLParam(r, "table"))
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// tableChange is a PATCH of a table: column changes, a move to another
// project or folder, or both. projectId "" moves it out of any project;
// a new project without folderId puts it at that project's root.
type tableChange struct {
	userdata.Change
	ProjectID *string `json:"projectId"`
	FolderID  *string `json:"folderId"`
}

func (s *Server) alterTable(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	var ch tableChange
	if !decode(w, r, &ch) {
		return
	}
	name := chi.URLParam(r, "table")
	t, err := st.GetTable(r.Context(), wsID(r), name)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	if ch.ProjectID != nil || ch.FolderID != nil {
		to := userdata.Place{ProjectID: t.ProjectID, FolderID: t.FolderID}
		if ch.ProjectID != nil && *ch.ProjectID != t.ProjectID {
			to = userdata.Place{ProjectID: *ch.ProjectID}
		}
		if ch.FolderID != nil {
			to.FolderID = *ch.FolderID
		}
		if to, err = s.tablePlace(r.Context(), wsID(r), to); err != nil {
			s.fail(w, r, err)
			return
		}
		from := userdata.Place{ProjectID: t.ProjectID, FolderID: t.FolderID}
		if to != from {
			if t, err = st.MoveTable(r.Context(), wsID(r), name, to); err != nil {
				s.tableFail(w, r, err)
				return
			}
			s.auditEvent(r, domain.AuditEvent{Action: "table.move", Target: t.Name, TargetName: t.Name, ProjectID: t.ProjectID,
				Details: map[string]any{"from": from, "to": to}})
		}
	}
	if len(ch.Add)+len(ch.Drop)+len(ch.Rename) > 0 {
		if t, err = st.AlterTable(r.Context(), wsID(r), name, ch.Change); err != nil {
			s.tableFail(w, r, err)
			return
		}
		s.auditEvent(r, domain.AuditEvent{Action: "table.alter", Target: t.Name, TargetName: t.Name, ProjectID: t.ProjectID})
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) dropTable(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	name := chi.URLParam(r, "table")
	if err := st.DropTable(r.Context(), wsID(r), name); err != nil {
		s.tableFail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "table.delete", Target: name, TargetName: name})
	w.WriteHeader(http.StatusNoContent)
}

// queryFromURL reads ?limit=&offset=&sort=col|-col&where=<json filters>.
func queryFromURL(r *http.Request) (userdata.Query, error) {
	q := userdata.Query{}
	v := r.URL.Query()
	q.Limit, _ = strconv.Atoi(v.Get("limit"))
	q.Offset, _ = strconv.Atoi(v.Get("offset"))
	for _, s := range strings.Split(v.Get("sort"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			q.Sort = append(q.Sort, userdata.Sort{Column: strings.TrimPrefix(s, "-"), Desc: strings.HasPrefix(s, "-")})
		}
	}
	if w := v.Get("where"); w != "" {
		if err := json.Unmarshal([]byte(w), &q.Where); err != nil {
			return q, fmt.Errorf("where: %w", err)
		}
	}
	return q, nil
}

type rowsPage struct {
	Rows  []userdata.Row `json:"rows"`
	Total int64          `json:"total"`
}

func (s *Server) listRows(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	q, err := queryFromURL(r)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	s.selectRows(w, r, st, q)
}

func (s *Server) queryRows(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	var q userdata.Query
	if !decode(w, r, &q) {
		return
	}
	s.selectRows(w, r, st, q)
}

func (s *Server) selectRows(w http.ResponseWriter, r *http.Request, st *userdata.Store, q userdata.Query) {
	rows, total, err := st.Select(r.Context(), wsID(r), chi.URLParam(r, "table"), q)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rowsPage{Rows: rows, Total: total})
}

// insertRows takes one row (an object) or several (a list).
func (s *Server) insertRows(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	var raw json.RawMessage
	if !decode(w, r, &raw) {
		return
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		var one map[string]any
		if err := json.Unmarshal(raw, &one); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", "send a row (object) or rows (list of objects)")
			return
		}
		rows = []map[string]any{one}
	}
	got, err := st.Insert(r.Context(), wsID(r), chi.URLParam(r, "table"), rows)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, got)
}

func rowID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, "rid"), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("row id must be a number")
	}
	return id, nil
}

func (s *Server) updateRow(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	id, err := rowID(r)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	var vals map[string]any
	if !decode(w, r, &vals) {
		return
	}
	row, err := st.Update(r.Context(), wsID(r), chi.URLParam(r, "table"), id, vals)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (s *Server) deleteRow(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	id, err := rowID(r)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	n, err := st.Delete(r.Context(), wsID(r), chi.URLParam(r, "table"), []userdata.Filter{{Column: "id", Op: "eq", Value: id}}, false)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "not_found", "row not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// exportCSV streams every row (up to 100 000) as CSV.
func (s *Server) exportCSV(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	name := chi.URLParam(r, "table")
	t, err := st.GetTable(r.Context(), wsID(r), name)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	cols := []string{"id"}
	for _, c := range t.Columns {
		cols = append(cols, c.Name)
	}
	cols = append(cols, "created_at", "updated_at")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write(cols)
	for off := 0; off < 100000; off += userdata.MaxRows {
		rows, _, err := st.Select(r.Context(), wsID(r), name, userdata.Query{Limit: userdata.MaxRows, Offset: off})
		if err != nil {
			s.Log.Error("export table", "table", name, "error", err)
			break
		}
		for _, row := range rows {
			rec := make([]string, len(cols))
			for i, c := range cols {
				rec[i] = cell(row[c])
			}
			_ = cw.Write(rec)
		}
		if len(rows) < userdata.MaxRows {
			break
		}
	}
	cw.Flush()
}

func cell(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return csvSafe(x)
	case map[string]any, []any:
		b, _ := json.Marshal(x)
		return string(b)
	case float64:
		// Numbers stay numbers: -5 is not a formula.
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case bool:
		return strconv.FormatBool(x)
	}
	return csvSafe(fmt.Sprint(v))
}

// importCSV adds the rows of a CSV file (first line: column names). Columns
// the table lacks are added as text; with ?create=1 a missing table is made.
func (s *Server) importCSV(w http.ResponseWriter, r *http.Request) {
	st, ok := s.tables(w)
	if !ok {
		return
	}
	name := chi.URLParam(r, "table")
	cr := csv.NewReader(io.LimitReader(r.Body, 20<<20))
	cr.FieldsPerRecord = -1
	head, err := cr.Read()
	if err != nil {
		s.tableFail(w, r, fmt.Errorf("read CSV header: %w", err))
		return
	}
	for i, h := range head {
		h = strings.TrimPrefix(strings.TrimSpace(h), "\ufeff")
		if userdata.ValidName(h) != nil {
			h = userdata.Slug(h)
		}
		head[i] = h
	}
	var rows []map[string]any
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			s.tableFail(w, r, fmt.Errorf("read CSV: %w", err))
			return
		}
		row := map[string]any{}
		for i, v := range rec {
			if i < len(head) && head[i] != "" && head[i] != "id" && head[i] != "created_at" && head[i] != "updated_at" {
				row[head[i]] = csvUnsafe(v)
			}
		}
		rows = append(rows, row)
	}
	t, err := st.GetTable(r.Context(), wsID(r), name)
	if errors.Is(err, userdata.ErrNotFound) && r.URL.Query().Get("create") == "1" {
		t, err = st.CreateTable(r.Context(), wsID(r), name, nil)
	}
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	have := map[string]bool{}
	for _, c := range t.Columns {
		have[c.Name] = true
	}
	var add []userdata.Column
	for _, h := range head {
		if h != "" && !have[h] && h != "id" && h != "created_at" && h != "updated_at" && userdata.ValidName(h) == nil {
			have[h] = true
			add = append(add, userdata.Column{Name: h, Type: userdata.Text})
		}
	}
	sort.Slice(add, func(i, j int) bool { return add[i].Name < add[j].Name })
	if len(add) > 0 {
		if _, err := st.AlterTable(r.Context(), wsID(r), name, userdata.Change{Add: add}); err != nil {
			s.tableFail(w, r, err)
			return
		}
	}
	got, err := st.Insert(r.Context(), wsID(r), name, rows)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "table.import", Target: name, TargetName: name, Details: map[string]any{"rows": len(got)}})
	writeJSON(w, http.StatusOK, map[string]any{"imported": len(got), "at": time.Now().UTC()})
}
