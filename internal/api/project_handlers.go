package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/store"
)

// location validates where a workflow lives: an empty project means the
// workspace's default project, an empty folder the project root.
func (s *Server) location(ctx context.Context, ws, projectID, folderID string) (string, string, error) {
	var p domain.Project
	var err error
	if projectID == "" {
		p, err = s.Store.DefaultProject(ctx, ws)
	} else {
		p, err = s.Store.Project(ctx, ws, projectID)
	}
	if err != nil {
		return "", "", domain.Invalid("projectId", "unknown project")
	}
	if folderID != "" {
		if _, err := s.Store.Folder(ctx, p.ID, folderID); err != nil {
			return "", "", domain.Invalid("folderId", "unknown folder in this project")
		}
	}
	return p.ID, folderID, nil
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.DefaultProject(r.Context(), wsID(r)); err != nil { // ensures one exists
		s.fail(w, r, err)
		return
	}
	list, err := s.Store.ListProjects(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if list == nil {
		list = []store.ProjectSummary{}
	}
	for i := range list {
		if list[i].Tables, err = s.tablesIn(r.Context(), list[i].WorkspaceID, list[i].ID, ""); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, list)
}

type projectInput struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var in projectInput
	if !decode(w, r, &in) {
		return
	}
	name, err := domain.ValidName("name", deref(in.Name))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := &domain.Project{WorkspaceID: wsID(r), Name: name, Description: strings.TrimSpace(deref(in.Description))}
	if err := s.Store.CreateProject(r.Context(), p); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "project.create", Target: p.ID, TargetName: p.Name, ProjectID: p.ID})
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) loadProject(w http.ResponseWriter, r *http.Request) (domain.Project, bool) {
	p, err := s.Store.Project(r.Context(), wsID(r), chi.URLParam(r, "pid"))
	if err != nil {
		s.fail(w, r, err)
		return p, false
	}
	return p, true
}

// getProject returns the project with its folders and workflows, which is
// everything the explorer needs in one request, and how many tables, apps
// and infrastructure resources it holds.
func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	folders, err := s.Store.ListFolders(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	wfs, err := s.Store.ListWorkflows(r.Context(), p.WorkspaceID, p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if folders == nil {
		folders = []domain.Folder{}
	}
	if wfs == nil {
		wfs = []store.WorkflowSummary{}
	}
	counts, err := s.Store.CountInProject(r.Context(), p.WorkspaceID, p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	tables, err := s.tablesIn(r.Context(), p.WorkspaceID, p.ID, "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": p, "folders": folders, "workflows": wfs,
		"counts": map[string]any{"workflows": len(wfs), "tables": tables, "apps": counts.Apps, "infra": counts.Infra(),
			"applications": counts.Applications, "routes": counts.Routes, "jobs": counts.Jobs, "volumes": counts.Volumes, "images": counts.Images, "other": counts.Other}})
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	var in projectInput
	if !decode(w, r, &in) {
		return
	}
	if in.Name != nil {
		name, err := domain.ValidName("name", *in.Name)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		p.Name = name
	}
	if in.Description != nil {
		p.Description = strings.TrimSpace(*in.Description)
	}
	if err := s.Store.UpdateProject(r.Context(), p); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "project.update", Target: p.ID, TargetName: p.Name, ProjectID: p.ID})
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	list, err := s.Store.ListProjects(r.Context(), p.WorkspaceID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(list) <= 1 {
		s.fail(w, r, domain.Invalid("project", "a workspace needs at least one project"))
		return
	}
	if n, err := s.tablesIn(r.Context(), p.WorkspaceID, p.ID, ""); err != nil {
		s.fail(w, r, err)
		return
	} else if n > 0 {
		s.fail(w, r, domain.Invalid("project", "move or delete its tables first"))
		return
	}
	if err := s.Store.DeleteProject(r.Context(), p.WorkspaceID, p.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "project.delete", Target: p.ID, TargetName: p.Name, ProjectID: p.ID})
	w.WriteHeader(http.StatusNoContent)
}

type folderInput struct {
	Name     *string `json:"name"`
	ParentID *string `json:"parentId"`
}

func (s *Server) createFolder(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	var in folderInput
	if !decode(w, r, &in) {
		return
	}
	name, err := domain.ValidName("name", deref(in.Name))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f := &domain.Folder{ProjectID: p.ID, ParentID: deref(in.ParentID), Name: name}
	if f.ParentID != "" {
		if _, err := s.Store.Folder(r.Context(), p.ID, f.ParentID); err != nil {
			s.fail(w, r, domain.Invalid("parentId", "unknown folder"))
			return
		}
	}
	if err := s.Store.CreateFolder(r.Context(), f); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "folder.create", Target: f.ID, TargetName: f.Name, ProjectID: f.ProjectID})
	writeJSON(w, http.StatusCreated, f)
}

func (s *Server) updateFolder(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	f, err := s.Store.Folder(r.Context(), p.ID, chi.URLParam(r, "fid"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var in folderInput
	if !decode(w, r, &in) {
		return
	}
	if in.Name != nil {
		if f.Name, err = domain.ValidName("name", *in.Name); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if in.ParentID != nil && *in.ParentID != f.ParentID {
		all, err := s.Store.ListFolders(r.Context(), p.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		parentOf := map[string]string{}
		known := false
		for _, x := range all {
			parentOf[x.ID] = x.ParentID
			known = known || x.ID == *in.ParentID
		}
		if *in.ParentID != "" && !known {
			s.fail(w, r, domain.Invalid("parentId", "unknown folder"))
			return
		}
		if domain.FolderCycle(f.ID, *in.ParentID, parentOf) {
			s.fail(w, r, domain.Invalid("parentId", "a folder cannot be moved into itself"))
			return
		}
		f.ParentID = *in.ParentID
	}
	if err := s.Store.UpdateFolder(r.Context(), f); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "folder.update", Target: f.ID, TargetName: f.Name, ProjectID: f.ProjectID})
	writeJSON(w, http.StatusOK, f)
}

func (s *Server) deleteFolder(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	if n, err := s.tablesIn(r.Context(), p.WorkspaceID, p.ID, chi.URLParam(r, "fid")); err != nil {
		s.fail(w, r, err)
		return
	} else if n > 0 {
		s.fail(w, r, domain.Invalid("folder", "the folder is not empty"))
		return
	}
	if err := s.Store.DeleteFolder(r.Context(), p.ID, chi.URLParam(r, "fid")); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "folder.delete", Target: chi.URLParam(r, "fid"), ProjectID: p.ID})
	w.WriteHeader(http.StatusNoContent)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
