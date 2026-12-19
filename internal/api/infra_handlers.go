package api

import (
	"context"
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
	rep, err := s.Infra.Usage(r.Context(), wsID(r))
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

// listContainers shows this workspace's containers (services' replicas,
// containers made by workflows, short-lived code runs).
func (s *Server) listContainers(w http.ResponseWriter, r *http.Request) {
	if s.Containers == nil {
		writeJSON(w, http.StatusOK, []container.Info{})
		return
	}
	list, err := s.Containers.List(r.Context(), map[string]string{container.LabelManaged: "true", container.LabelWorkspace: wsID(r)}, true)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(list))
}

func (s *Server) loadContainer(w http.ResponseWriter, r *http.Request) (container.Info, bool) {
	if s.Containers == nil {
		s.fail(w, r, domain.ErrNotFound)
		return container.Info{}, false
	}
	info, err := s.Containers.Inspect(r.Context(), chi.URLParam(r, "cid"))
	if err != nil || info.Labels[container.LabelWorkspace] != wsID(r) {
		s.fail(w, r, domain.ErrNotFound)
		return container.Info{}, false
	}
	return info, true
}

func (s *Server) containerLogs(w http.ResponseWriter, r *http.Request) {
	info, ok := s.loadContainer(w, r)
	if !ok {
		return
	}
	lines, err := s.Containers.Logs(r.Context(), info.ID, tailParam(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(lines))
}

func (s *Server) containerAction(w http.ResponseWriter, r *http.Request) {
	info, ok := s.loadContainer(w, r)
	if !ok {
		return
	}
	var err error
	action := chi.URLParam(r, "action")
	if action == "stop" {
		err = s.Containers.Stop(r.Context(), info.ID, -1) // the container's own stop timeout
	} else {
		err = s.Containers.Start(r.Context(), info.ID)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra.container." + map[string]string{"stop": "stopped", "start": "started"}[action],
		Target: info.Name, TargetName: info.Name, WorkflowID: info.Labels[container.LabelWorkflow]})
	info, _ = s.Containers.Inspect(r.Context(), info.ID)
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) deleteContainer(w http.ResponseWriter, r *http.Request) {
	info, ok := s.loadContainer(w, r)
	if !ok {
		return
	}
	if err := s.Containers.Remove(r.Context(), info.ID, true); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra.container.removed", Target: info.Name, TargetName: info.Name, WorkflowID: info.Labels[container.LabelWorkflow]})
	w.WriteHeader(http.StatusNoContent)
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
// when the caller's role may manage them (see infra.AllowSecrets).
func secretsCtx(r *http.Request) context.Context {
	if role, _ := r.Context().Value(ctxRole).(domain.Role); role.Can(domain.ActManageCreds) {
		return infra.AllowSecrets(r.Context())
	}
	return r.Context()
}
