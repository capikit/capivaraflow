package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
)

// eventQuery reads the filters every events endpoint takes: type
// (normal|warning), since (RFC 3339: last seen after it, for polling) and
// limit (default 100, at most 1000).
func eventQuery(r *http.Request) (domain.InfraEventQuery, error) {
	v := r.URL.Query()
	q := domain.InfraEventQuery{WorkspaceID: wsID(r), Kind: v.Get("kind"), Type: v.Get("type")}
	if s := v.Get("since"); s != "" {
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return q, domain.Invalid("since", "since is a time like 2026-12-16T10:00:00Z")
		}
		q.Since = t
	}
	q.Limit, _ = strconv.Atoi(v.Get("limit"))
	return q, nil
}

// listInfraEvents returns the workspace's infrastructure events
// (GET /infra/events?kind=&type=&since=&limit=).
func (s *Server) listInfraEvents(w http.ResponseWriter, r *http.Request) {
	q, err := eventQuery(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.Infra.Events(r.Context(), q)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(out))
}

// objectEvents serves GET /services/{sid}/events, /jobs/{jid}/events and
// /domains/{name}/events.
func (s *Server) objectEvents(kind, param string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, err := eventQuery(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out, err := s.Infra.ObjectEvents(r.Context(), wsID(r), kind, chi.URLParam(r, param), q)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, nonNil(out))
	}
}
