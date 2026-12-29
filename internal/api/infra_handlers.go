package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
)

// infraStatus tells the UI what this server can run.
func (s *Server) infraStatus(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"engine": "", "limitsNote": s.ContainerNote}
	if s.Containers != nil {
		out["engine"] = s.Containers.Name()
	}
	writeJSON(w, http.StatusOK, out)
}

// infraUsage measures the workspace's running containers and sums them per
// application ("kubectl top").
func (s *Server) infraUsage(w http.ResponseWriter, r *http.Request) {
	rep, err := s.Infra.Workloads().Usage(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

type serviceView struct {
	domain.Service
	Status domain.ServiceStatus `json:"status"`
}

// infraSummary is the overview of the workspace's infrastructure: every
// kind counted by state, its containers and what failed.
func (s *Server) infraSummary(w http.ResponseWriter, r *http.Request) {
	if s.Infra == nil {
		writeJSON(w, http.StatusOK, infra.Summary{Kinds: map[string]infra.Tally{}, Failed: []infra.Problem{}})
		return
	}
	project, all, err := s.projectFilter(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !all && project == "" {
		project = infra.NoProject
	}
	sum, err := s.Infra.SummaryOf(r.Context(), wsID(r), project)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

// ctrs is the service the container routes use: the infrastructure's, or
// one over the server's engine alone (a server without infrastructure
// still lists the containers workflow steps start).
func (s *Server) ctrs() *infra.Manager {
	if s.Infra != nil && s.Infra.Engine != nil {
		return s.Infra
	}
	if s.Containers == nil {
		return nil
	}
	return &infra.Manager{Engine: s.Containers}
}

// listContainers shows this workspace's containers (copies, job runs,
// containers made by workflows, short-lived code runs).
func (s *Server) listContainers(w http.ResponseWriter, r *http.Request) {
	m := s.ctrs()
	if m == nil {
		writeJSON(w, http.StatusOK, []container.Info{})
		return
	}
	list, err := m.Containers(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) loadContainer(w http.ResponseWriter, r *http.Request) (container.Info, bool) {
	m := s.ctrs()
	if m == nil {
		s.fail(w, r, domain.ErrNotFound)
		return container.Info{}, false
	}
	info, err := m.Container(r.Context(), wsID(r), chi.URLParam(r, "cid"))
	if err != nil {
		s.fail(w, r, err)
		return container.Info{}, false
	}
	return info, true
}

func (s *Server) containerLogs(w http.ResponseWriter, r *http.Request) {
	m := s.ctrs()
	if m == nil {
		s.fail(w, r, domain.ErrNotFound)
		return
	}
	lines, err := m.ContainerLogs(r.Context(), wsID(r), chi.URLParam(r, "cid"), tailParam(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, lines)
}

func (s *Server) containerAction(w http.ResponseWriter, r *http.Request) {
	s.actOnContainer(w, r, chi.URLParam(r, "action"))
}

func (s *Server) deleteContainer(w http.ResponseWriter, r *http.Request) {
	s.actOnContainer(w, r, "remove")
}

func (s *Server) actOnContainer(w http.ResponseWriter, r *http.Request, action string) {
	m := s.ctrs()
	if m == nil {
		s.fail(w, r, domain.ErrNotFound)
		return
	}
	info, err := m.ContainerAct(r.Context(), wsID(r), chi.URLParam(r, "cid"), action)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra.container." + map[string]string{"stop": "stopped", "start": "started", "remove": "removed"}[action],
		Target: info.Name, TargetName: info.Name, WorkflowID: info.Labels[container.LabelWorkflow]})
	if action == "remove" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func tailParam(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	if n <= 0 || n > 5000 {
		n = 300
	}
	return n
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// secretsCtx lets the request make applications and jobs read connections
// when the caller's role may manage them (see infra.AllowSecrets). A
// workflow's files get only the ones its step names.
func secretsCtx(r *http.Request) context.Context {
	if !roleOf(r).Can(domain.ActManageCreds) {
		return r.Context()
	}
	if run := runFrom(r); run != nil {
		return run.allowSecrets(r.Context())
	}
	return infra.AllowSecrets(r.Context())
}

// secretRefusal says why the request may not change a secret, "" when it
// may.
func secretRefusal(r *http.Request, name string) string {
	if !roleOf(r).Can(domain.ActManageCreds) {
		if runFrom(r) != nil {
			return fmt.Sprintf("this step acts as %s, and only an owner or admin changes secrets", userFrom(r).Name)
		}
		return "your role cannot change secrets"
	}
	if err := infra.NeedSecrets(secretsCtx(r), name); err != nil {
		return err.Error()
	}
	return ""
}
