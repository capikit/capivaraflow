package api

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
)

// The versions of an app: what it was after each change. The store keeps one
// when it saves (store/app_versions.go); revisionCtx tells it who changed the
// app and from where.

func (s *Server) listAppVersions(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.App(r.Context(), wsID(r), chi.URLParam(r, "app"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := s.Store.AppVersions(r.Context(), a.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// appVersion loads the app and the version named in the address.
func (s *Server) appVersion(w http.ResponseWriter, r *http.Request) (a domain.App, v domain.AppVersion, ok bool) {
	a, err := s.Store.App(r.Context(), wsID(r), chi.URLParam(r, "app"))
	if err == nil {
		n, _ := strconv.Atoi(chi.URLParam(r, "version"))
		v, err = s.Store.AppVersion(r.Context(), a, n)
	}
	if err != nil {
		s.fail(w, r, err)
		return a, v, false
	}
	return a, v, true
}

func (s *Server) getAppVersion(w http.ResponseWriter, r *http.Request) {
	if _, v, ok := s.appVersion(w, r); ok {
		writeJSON(w, http.StatusOK, v)
	}
}

// restoreAppVersion makes the app what it was in a version, as a new one:
// what it was until now stays in the list.
func (s *Server) restoreAppVersion(w http.ResponseWriter, r *http.Request) {
	_, v, ok := s.appVersion(w, r)
	if !ok {
		return
	}
	if v.Current {
		s.fail(w, r, domain.Invalid("version", fmt.Sprintf("version %d is what the app is now", v.Number)))
		return
	}
	ctx := revisionCtx(r.Context(), r, "")
	info, _ := domain.RevisionInfoFrom(ctx)
	info.RestoredFrom = v.Number
	out, err := s.Store.SaveApp(domain.WithRevisionInfo(ctx, info), *v.App)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "app.restore", Target: out.ID, TargetName: out.Name, ProjectID: out.ProjectID,
		Details: map[string]any{"version": v.Number}})
	writeJSON(w, http.StatusOK, appAt{App: out, URL: s.appURL(r, out.ID)})
}
