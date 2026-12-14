package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"llmflow/internal/domain"
)

type jobView struct {
	domain.Job
	Running int            `json:"running"`
	NextRun *time.Time     `json:"nextRun,omitempty"`
	LastRun *domain.JobRun `json:"lastRun,omitempty"`
}

func (s *Server) jobView(r *http.Request, j domain.Job) jobView {
	v := jobView{Job: j}
	if s.Jobs != nil {
		v.Running, v.NextRun = s.Jobs.Running(j.ID), s.Jobs.Next(j.ID)
	}
	if runs, err := s.Store.JobRuns(r.Context(), j.ID, 1); err == nil && len(runs) > 0 {
		v.LastRun = &runs[0]
	}
	return v
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Jobs(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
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
		j.Name, j.CreatedBy, action = cur.Name, cur.CreatedBy, "infra.job.update"
	} else {
		j.CreatedBy = userFrom(r).ID
		if _, err := s.Store.Job(r.Context(), wsID(r), j.Name); err == nil {
			s.fail(w, r, domain.Invalid("name", "a job with this name exists"))
			return
		}
	}
	j.ID, j.WorkspaceID = "", wsID(r)
	out, err := s.Store.SaveJob(r.Context(), j)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.Jobs != nil {
		s.Jobs.Sync(r.Context())
	}
	s.auditEvent(r, domain.AuditEvent{Action: action, Target: out.Name, TargetName: out.Name, ProjectID: out.ProjectID,
		Details: map[string]any{"image": out.Image, "schedule": out.Schedule}})
	writeJSON(w, http.StatusOK, s.jobView(r, out))
}

func (s *Server) deleteJob(w http.ResponseWriter, r *http.Request) {
	j, ok := s.loadJob(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteJob(r.Context(), j.WorkspaceID, j.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	if s.Jobs != nil {
		s.Jobs.Sync(r.Context())
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra.job.delete", Target: j.Name, TargetName: j.Name, ProjectID: j.ProjectID})
	w.WriteHeader(http.StatusNoContent)
}

// runJob starts a run in the background and returns it.
func (s *Server) runJob(w http.ResponseWriter, r *http.Request) {
	if s.Jobs == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "containers are unavailable on this server")
		return
	}
	j, ok := s.loadJob(w, r)
	if !ok {
		return
	}
	run, err := s.Jobs.Launch(r.Context(), j, "manual", nil)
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
	runs, err := s.Store.JobRuns(r.Context(), j.ID, 50)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(runs))
}

func (s *Server) stopJobRun(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.loadJob(w, r); !ok || s.Jobs == nil {
		return
	}
	if err := s.Jobs.Stop(r.Context(), chi.URLParam(r, "run")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
