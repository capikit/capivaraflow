package api

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
)

// projectActivity is the audit trail of one project: who changed, ran,
// published or touched infrastructure through its workflows.
func (s *Server) projectActivity(w http.ResponseWriter, r *http.Request) {
	p, err := s.Store.Project(r.Context(), wsID(r), chi.URLParam(r, "pid"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeAudit(w, r, domain.AuditQuery{WorkspaceID: p.WorkspaceID, ProjectID: p.ID})
}

// writeAudit applies the common filters (?workflowId, actor, action prefix,
// before, limit) and answers JSON or, with ?format=csv, a CSV download.
func (s *Server) writeAudit(w http.ResponseWriter, r *http.Request, q domain.AuditQuery) {
	v := r.URL.Query()
	q.WorkflowID, q.Actor, q.ActionPrefix = v.Get("workflowId"), v.Get("actor"), v.Get("action")
	if b := v.Get("before"); b != "" {
		t, err := time.Parse(time.RFC3339Nano, b)
		if err != nil {
			s.fail(w, r, domain.Invalid("before", "use an RFC 3339 time"))
			return
		}
		q.Before = t
	}
	q.Limit, _ = strconv.Atoi(v.Get("limit"))
	csvOut := v.Get("format") == "csv"
	if csvOut && q.Limit == 0 {
		q.Limit = 1000
	}
	list, err := s.Store.ListAudit(r.Context(), q)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if list == nil {
		list = []domain.AuditEvent{}
	}
	if !csvOut {
		writeJSON(w, http.StatusOK, list)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="capivaraflow-audit-%s.csv"`, time.Now().UTC().Format("20060102-150405")))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"time", "actor", "user", "via", "ip", "action", "target", "target_name", "workflow_id", "execution_id", "details"})
	for _, e := range list {
		d, _ := json.Marshal(e.Details)
		if e.Details == nil {
			d = nil
		}
		_ = cw.Write([]string{e.CreatedAt.UTC().Format(time.RFC3339), e.Actor, csvSafe(e.UserName), e.Via, e.IP, e.Action, csvSafe(e.Target),
			csvSafe(e.TargetName), e.WorkflowID, e.ExecutionID, csvSafe(string(d))})
	}
	cw.Flush()
}

// csvSafe stops spreadsheet formula injection (OWASP): a text cell that
// starts with =, +, -, @, a tab or a carriage return gets a leading ' so
// spreadsheets show it as text instead of running it.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// csvUnsafe undoes csvSafe on import, so an exported table comes back as it was.
func csvUnsafe(s string) string {
	if len(s) > 1 && s[0] == '\'' && strings.ContainsRune("=+-@\t\r", rune(s[1])) {
		return s[1:]
	}
	return s
}
