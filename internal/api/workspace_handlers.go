package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"capivaraflow/internal/domain"
)

// Workspaces: listed and created by anyone with an account; renamed, passed
// on to one of its admins and deleted by the owner; left by any other member.

func (s *Server) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	wss, err := s.workspacesOf(r.Context(), userFrom(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	reached := wss[:0:0]
	for _, ws := range wss {
		if keyReaches(r, ws.ID) {
			reached = append(reached, ws)
		}
	}
	writeJSON(w, http.StatusOK, reached)
}

// workspaceName reads and checks the name a workspace is given.
func (s *Server) workspaceName(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return "", false
	}
	name := strings.TrimSpace(in.Name)
	switch {
	case name == "":
		s.fail(w, r, domain.Invalid("name", "required"))
	case len(name) > 200:
		s.fail(w, r, domain.Invalid("name", "too long"))
	default:
		return name, true
	}
	return "", false
}

func (s *Server) createWorkspace(w http.ResponseWriter, r *http.Request) {
	name, ok := s.workspaceName(w, r)
	if !ok {
		return
	}
	ws, err := s.Store.CreateWorkspace(r.Context(), name, userFrom(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{WorkspaceID: ws.ID, Action: "workspace.create", Target: ws.ID, TargetName: ws.Name})
	writeJSON(w, http.StatusCreated, domain.WorkspaceWithRole{Workspace: ws, Role: domain.RoleOwner})
}

// loadWorkspace reads the workspace of the address. toChange refuses the
// system one, which belongs to the server: nobody renames it, passes it on,
// leaves it or deletes it.
func (s *Server) loadWorkspace(w http.ResponseWriter, r *http.Request, toChange bool) (domain.WorkspaceWithRole, bool) {
	ws, err := s.Store.Workspace(r.Context(), wsID(r))
	if err == nil && toChange && ws.System {
		err = domain.Invalid("workspace", "the system workspace belongs to the server and stays as it is")
	}
	if err != nil {
		s.fail(w, r, err)
		return domain.WorkspaceWithRole{}, false
	}
	role, _ := r.Context().Value(ctxRole).(domain.Role)
	return domain.WorkspaceWithRole{Workspace: ws, Role: role}, true
}

// workspaceContents counts what a workspace holds and what is at work in it.
func (s *Server) workspaceContents(ctx context.Context, ws string) (domain.WorkspaceContents, error) {
	c, err := s.Store.WorkspaceContents(ctx, ws)
	if err != nil {
		return c, err
	}
	if s.UserData != nil {
		list, err := s.UserData.ListTables(ctx, ws)
		if err != nil {
			return c, err
		}
		c.Tables = len(list)
		for _, t := range list {
			c.Rows += t.Rows
		}
	}
	if s.Rooms != nil {
		rooms, err := s.Store.ListRooms(ctx, ws, "")
		if err != nil {
			return c, err
		}
		for _, rm := range rooms {
			if s.Rooms.Busy(rm.ID) {
				c.Answers++
			}
		}
	}
	if s.Infra != nil {
		// What a workflow step started on its own is in no list of resources.
		running, err := s.Infra.Containers(ctx, ws)
		if err != nil {
			return c, err
		}
		if n := len(running); n > 0 && c.Infra["container"] == 0 && c.Infra["job"] == 0 {
			c.Infra["container"] = n
		}
	}
	if s.Manifests != nil {
		c.Manifests = s.Manifests.FilesFor(ws)
	}
	return c, nil
}

// getWorkspace answers a workspace with the caller's role and what it holds.
func (s *Server) getWorkspace(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.loadWorkspace(w, r, false)
	if !ok {
		return
	}
	c, err := s.workspaceContents(r.Context(), ws.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		domain.WorkspaceWithRole
		Contents domain.WorkspaceContents `json:"contents"`
	}{ws, c})
}

func (s *Server) renameWorkspace(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.loadWorkspace(w, r, true)
	if !ok {
		return
	}
	name, ok := s.workspaceName(w, r)
	if !ok {
		return
	}
	if name != ws.Name {
		if err := s.Store.RenameWorkspace(r.Context(), ws.ID, name); err != nil {
			s.fail(w, r, err)
			return
		}
		s.auditEvent(r, domain.AuditEvent{Action: "workspace.rename", Target: ws.ID, TargetName: name, Details: map[string]any{"from": ws.Name}})
		ws.Name = name
	}
	writeJSON(w, http.StatusOK, ws)
}

// passWorkspaceOn makes one of the admins the owner; whoever owned it stays
// as an admin.
func (s *Server) passWorkspaceOn(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.loadWorkspace(w, r, true)
	if !ok {
		return
	}
	var in struct {
		UserID string `json:"userId"`
	}
	if !decode(w, r, &in) {
		return
	}
	to, err := s.Store.UserByID(r.Context(), in.UserID)
	if err == nil {
		err = s.Store.PassWorkspaceOn(r.Context(), ws.ID, to.ID)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "workspace.owner", Target: to.ID, TargetName: to.Email})
	ws.Role = domain.RoleAdmin
	writeJSON(w, http.StatusOK, ws)
}

func (s *Server) leaveWorkspace(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.loadWorkspace(w, r, true)
	if !ok {
		return
	}
	u := userFrom(r)
	err := s.Store.RemoveMember(r.Context(), ws.ID, u.ID)
	if errors.Is(err, domain.ErrOwner) {
		err = domain.Invalid("workspace", "you own this workspace: pass it on to one of its admins first, or delete it")
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "member.leave", Target: ws.ID, TargetName: ws.Name})
	w.WriteHeader(http.StatusNoContent)
}

// deleteWorkspace deletes a workspace with everything in it, for good. It
// takes the workspace's name, typed, and refuses while something in it runs or
// has a way of its own to be deleted (infrastructure), saying what.
func (s *Server) deleteWorkspace(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.loadWorkspace(w, r, true)
	if !ok {
		return
	}
	if strings.TrimSpace(r.URL.Query().Get("name")) != ws.Name {
		s.fail(w, r, domain.Invalid("name", "give the workspace's exact name to delete it"))
		return
	}
	c, err := s.workspaceContents(r.Context(), ws.ID)
	if err == nil && c.InUse() != "" {
		err = &domain.WorkspaceInUse{Contents: c}
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	providers, err := s.Store.ListProviders(r.Context(), ws.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Store.DeleteWorkspace(r.Context(), ws.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	// It is gone: the rest is tidied even if whoever asked has left. A
	// schedule that fired meanwhile may have written a row, so the rows are
	// looked for again once nothing starts any more.
	ctx := context.WithoutCancel(r.Context())
	tidy := func(what string, err error) {
		if err != nil {
			s.Log.Error("delete workspace", "workspace", ws.ID, "what", what, "error", err)
		}
	}
	tidy("triggers", s.Scheduler.Reload(ctx))
	tidy("rows", s.Store.ForgetWorkspace(ctx, ws.ID))
	if s.UserData != nil {
		tidy("tables", s.UserData.DeleteWorkspace(ws.ID))
	}
	if s.Media != nil {
		tidy("pictures", s.Media.DeleteWorkspace(ws.ID))
	}
	for _, p := range providers {
		s.LLM.Invalidate(ws.ID + "/" + p.ID)
	}
	s.auditServer(r, domain.AuditEvent{Action: "workspace.delete", Target: ws.ID, TargetName: ws.Name,
		Details: map[string]any{"workflows": c.Workflows, "tables": c.Tables, "rows": c.Rows, "apps": c.Apps, "connections": c.Connections, "members": c.Members}})
	w.WriteHeader(http.StatusNoContent)
}
