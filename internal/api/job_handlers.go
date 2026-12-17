package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
)

type jobView struct {
	domain.Job
	Running int            `json:"running"`
	NextRun *time.Time     `json:"nextRun,omitempty"`
	LastRun *domain.JobRun `json:"lastRun,omitempty"`
}

func (s *Server) jobView(r *http.Request, j domain.Job) jobView {
	v := jobView{Job: j}
	if jr := s.Infra.Jobs; jr != nil {
		v.Running, v.NextRun = jr.Running(j.ID), jr.Next(j.ID)
	}
	if runs, err := s.Store.JobRuns(r.Context(), j.ID, 1); err == nil && len(runs) > 0 {
		v.LastRun = &runs[0]
	}
	return v
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	project, all, err := s.projectFilter(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := s.Store.Jobs(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list = inProject(list, project, all, func(x domain.Job) string { return x.ProjectID })
	out := make([]jobView, len(list))
	for i, j := range list {
		out[i] = s.jobView(r, j)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) loadJob(w http.ResponseWriter, r *http.Request) (domain.Job, bool) {
	j, err := s.Store.Job(r.Context(), wsID(r), chi.URLParam(r, "jid"))
	if err != nil {
		s.fail(w, r, err)
		return j, false
	}
	return j, true
}

// getJob returns one job, by id or name, with its live state and last run.
func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	j, err := s.Infra.Job(r.Context(), wsID(r), chi.URLParam(r, "jid"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.jobView(r, j))
}

// saveJob creates a job (POST) or replaces one (PUT /jobs/{jid}).
func (s *Server) saveJob(w http.ResponseWriter, r *http.Request) {
	var j domain.Job
	if !decode(w, r, &j) {
		return
	}
	action := "infra.job.create"
	if chi.URLParam(r, "jid") != "" {
		cur, ok := s.loadJob(w, r)
		if !ok {
			return
		}
		j.Name, action = cur.Name, "infra.job.update"
	} else if _, err := s.Store.Job(r.Context(), wsID(r), j.Name); err == nil {
		s.fail(w, r, domain.Invalid("name", "a job with this name exists"))
		return
	}
	j.WorkspaceID, j.CreatedBy = wsID(r), userFrom(r).ID
	out, err := s.Infra.SaveJob(secretsCtx(r), j)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: action, Target: out.Name, TargetName: out.Name, ProjectID: out.ProjectID,
		Details: withSecrets(map[string]any{"image": out.Image, "schedule": out.Schedule, "retries": out.Retries,
			"concurrency": out.Concurrency, "historyLimit": out.HistoryLimit}, out.Secrets())})
	writeJSON(w, http.StatusOK, s.jobView(r, out))
}

func (s *Server) deleteJob(w http.ResponseWriter, r *http.Request) {
	j, ok := s.loadJob(w, r)
	if !ok {
		return
	}
	if err := s.Infra.DeleteJob(r.Context(), j.WorkspaceID, j.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra.job.delete", Target: j.Name, TargetName: j.Name, ProjectID: j.ProjectID})
	w.WriteHeader(http.StatusNoContent)
}

// runJob starts a run in the background and returns it.
func (s *Server) runJob(w http.ResponseWriter, r *http.Request) {
	if s.Infra.Jobs == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "containers are unavailable on this server")
		return
	}
	j, ok := s.loadJob(w, r)
	if !ok {
		return
	}
	run, err := s.Infra.Jobs.Launch(r.Context(), j, "manual", nil)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra.job.run", Target: j.Name, TargetName: j.Name, ProjectID: j.ProjectID})
	writeJSON(w, http.StatusAccepted, run)
}

func (s *Server) jobRuns(w http.ResponseWriter, r *http.Request) {
	j, ok := s.loadJob(w, r)
	if !ok {
		return
	}
	runs, err := s.Store.JobRuns(r.Context(), j.ID, j.HistoryLimit)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(runs))
}

func (s *Server) stopJobRun(w http.ResponseWriter, r *http.Request) {
	if s.Infra.Jobs == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "containers are unavailable on this server")
		return
	}
	j, ok := s.loadJob(w, r)
	if !ok {
		return
	}
	run := chi.URLParam(r, "run")
	// The runner checks that the run is one of this job's: the job was
	// loaded scoped to the workspace, the run id came from the URL.
	if err := s.Infra.Jobs.Stop(r.Context(), j.ID, run); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra.job.run.stop", Target: j.Name, TargetName: j.Name, ProjectID: j.ProjectID,
		Details: map[string]any{"run": run}})
	w.WriteHeader(http.StatusNoContent)
}
