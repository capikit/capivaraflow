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

func (s *Server) listServices(w http.ResponseWriter, r *http.Request) {
	if s.Orchestrator == nil {
		writeJSON(w, http.StatusOK, []serviceView{})
		return
	}
	project, all, err := s.projectFilter(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := s.Orchestrator.List(r.Context(), wsID(r), "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list = inProject(list, project, all, func(x domain.Service) string { return x.ProjectID })
	out := make([]serviceView, 0, len(list))
	for _, svc := range list {
		out = append(out, serviceView{svc, s.Orchestrator.Status(svc)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) loadService(w http.ResponseWriter, r *http.Request) (domain.Service, bool) {
	if s.Orchestrator == nil {
		s.fail(w, r, domain.ErrNotFound)
		return domain.Service{}, false
	}
	svc, err := s.Orchestrator.Get(r.Context(), wsID(r), chi.URLParam(r, "sid"))
	if err != nil {
		s.fail(w, r, err)
		return domain.Service{}, false
	}
	return svc, true
}

func (s *Server) getService(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.loadService(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, serviceView{svc, s.Orchestrator.Status(svc)})
}

func (s *Server) serviceLogs(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.loadService(w, r)
	if !ok {
		return
	}
	lines, err := s.Orchestrator.Logs(r.Context(), svc, tailParam(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(lines))
}

func (s *Server) serviceAction(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.loadService(w, r)
	if !ok {
		return
	}
	action := chi.URLParam(r, "action")
	var err error
	switch action {
	case "restart":
		svc, err = s.Orchestrator.Restart(revisionCtx(r.Context(), r, domain.RevisionRestart), svc.WorkspaceID, svc.ID)
	case "stop", "start":
		svc.Stopped = action == "stop"
		svc, _, err = s.Orchestrator.Apply(revisionCtx(r.Context(), r, ""), svc)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra.service." + map[string]string{"restart": "restarted", "stop": "stopped", "start": "started"}[action],
		Target: svc.Name, TargetName: svc.Name, ProjectID: svc.ProjectID})
	writeJSON(w, http.StatusOK, serviceView{svc, s.Orchestrator.Status(svc)})
}

func (s *Server) deleteService(w http.ResponseWriter, r *http.Request) {
	svc, ok := s.loadService(w, r)
	if !ok {
		return
	}
	if _, err := s.Orchestrator.Remove(r.Context(), svc.WorkspaceID, svc.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra.service.removed", Target: svc.Name, TargetName: svc.Name, ProjectID: svc.ProjectID})
	w.WriteHeader(http.StatusNoContent)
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

func (s *Server) listImages(w http.ResponseWriter, r *http.Request) {
	if s.Containers == nil {
		writeJSON(w, http.StatusOK, []container.ImageInfo{})
		return
	}
	list, err := s.Containers.Images(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Images other workspaces pulled with their own login, or built, are
	// theirs; instance administrators, who manage the store, see them all.
	if !userFrom(r).IsAdmin {
		list = container.VisibleImages(s.Containers, list, wsID(r))
	}
	writeJSON(w, http.StatusOK, nonNil(list))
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

// saveService creates an application (POST, or replaces it when the name
// exists) or replaces one (PUT /services/{sid}); the orchestrator then moves
// it there, with a rolling update when the spec changes.
func (s *Server) saveService(w http.ResponseWriter, r *http.Request) {
	var svc domain.Service
	if !decode(w, r, &svc) {
		return
	}
	if sid := chi.URLParam(r, "sid"); sid != "" {
		cur, ok := s.loadService(w, r)
		if !ok {
			return
		}
		svc.Name = cur.Name
	}
	svc.WorkspaceID, svc.CreatedBy = wsID(r), userFrom(r).ID
	out, changed, err := s.Infra.SaveService(revisionCtx(secretsCtx(r), r, ""), svc)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if changed {
		s.auditEvent(r, domain.AuditEvent{Action: "infra.service.applied", Target: out.Name, TargetName: out.Name, ProjectID: out.ProjectID,
			Details: withSecrets(map[string]any{"image": out.Image, "replicas": out.Replicas}, out.Secrets())})
	}
	writeJSON(w, http.StatusOK, serviceView{out, s.Orchestrator.Status(out)})
}

// applyInfra applies an application, route or job file.
func (s *Server) applyInfra(w http.ResponseWriter, r *http.Request) {
	var body struct {
		YAML   string `json:"yaml"`
		DryRun bool   `json:"dryRun"`
	}
	if !decode(w, r, &body) {
		return
	}
	res, err := s.Infra.Apply(revisionCtx(secretsCtx(r), r, domain.RevisionYAML), wsID(r), userFrom(r).ID, []byte(body.YAML), body.DryRun)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !body.DryRun && res.Action != "unchanged" {
		s.auditEvent(r, domain.AuditEvent{Action: "infra." + res.Kind + "." + res.Action, Target: res.Name, TargetName: res.Name,
			Details: withSecrets(map[string]any{"via": "file"}, res.Secrets)})
	}
	writeJSON(w, http.StatusOK, res)
}

// exportInfra returns an application, route or job as a file.
func (s *Server) exportInfra(w http.ResponseWriter, r *http.Request) {
	data, err := s.Infra.Export(r.Context(), wsID(r), r.URL.Query().Get("kind"), r.URL.Query().Get("name"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Write(data)
}

// secretsCtx lets the request make applications and jobs read connections
// when the caller's role may manage them (see infra.AllowSecrets).
func secretsCtx(r *http.Request) context.Context {
	if role, _ := r.Context().Value(ctxRole).(domain.Role); role.Can(domain.ActManageCreds) {
		return infra.AllowSecrets(r.Context())
	}
	return r.Context()
}

// withSecrets adds the names of the connections a resource reads to audit
// details; values never reach the audit log.
func withSecrets(details map[string]any, names []string) map[string]any {
	if len(names) > 0 {
		details["secrets"] = names
	}
	return details
}
