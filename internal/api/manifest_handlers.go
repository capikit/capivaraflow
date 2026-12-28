package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/manifest"
)

// catalog gives the manifest package the step types and the workspace's
// connections.
func (s *Server) catalog(ctx context.Context, ws string) (manifest.Catalog, error) {
	cat := manifest.NewCatalog(s.Engine.Registry().List())
	cat.Unknown = s.Engine.Registry().UnknownType
	creds, err := s.Store.ListCredentials(ctx, ws)
	if err != nil {
		return cat, err
	}
	cat.ConnectionID = func(name string) (string, bool) {
		if strings.HasPrefix(name, domain.ContainerConnection) {
			return name, true // a container of the workspace, by its name
		}
		var found []string
		for _, c := range creds {
			if c.ID == name {
				return c.ID, true
			}
			if strings.EqualFold(c.Name, name) {
				found = append(found, c.ID)
			}
		}
		if len(found) == 1 {
			return found[0], true
		}
		return "", false
	}
	names, err := s.Store.WorkflowNames(ctx, ws)
	if err != nil {
		return cat, err
	}
	cat.WorkflowName, cat.WorkflowID = names.Name, names.ID
	cat.ConnectionName = func(id string) string {
		for _, c := range creds {
			if c.ID == id {
				return c.Name
			}
		}
		return id
	}
	return cat, nil
}

// exportWorkflow returns a workflow as a YAML manifest.
func (s *Server) exportWorkflow(w http.ResponseWriter, r *http.Request) {
	wf, ok := s.loadWorkflow(w, r)
	if !ok {
		return
	}
	out, err := s.exportManifest(r.Context(), wsID(r), wf)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	_, _ = w.Write(out)
}

func (s *Server) exportManifest(ctx context.Context, ws string, wf domain.Workflow) ([]byte, error) {
	cat, err := s.catalog(ctx, ws)
	if err != nil {
		return nil, err
	}
	project := ""
	if p, err := s.Store.Project(ctx, ws, wf.ProjectID); err == nil {
		project = p.Name
	}
	folders, err := s.Store.ListFolders(ctx, wf.ProjectID)
	if err != nil {
		return nil, err
	}
	cat.FolderPath = func(id string) string { return domain.FolderPath(folders, id) }
	return manifest.Export(wf, project, cat)
}

// ApplyResult says what applying a manifest did.
type ApplyResult struct {
	Workflow *domain.Workflow `json:"workflow,omitempty"`
	Created  bool             `json:"created"`
	Changed  bool             `json:"changed"`
	DryRun   bool             `json:"dryRun,omitempty"`
	// Publishes: with publish, what runs is not what the file says, so the
	// workflow is published (in a dry run: would be).
	Publishes bool                    `json:"publishes,omitempty"`
	Published *domain.WorkflowVersion `json:"published,omitempty"`
	// Released are resources whose steps the publish took out: they stay,
	// with no owner.
	Released []infra.Outcome `json:"released,omitempty"`
	// Changes is what differs, field by field, when only checking (dry run)
	// a workflow that exists; secrets are never in it.
	Changes  []resource.Change  `json:"changes,omitempty"`
	Problems []manifest.Problem `json:"problems"`
}

// applyWorkflow creates or updates a workflow from a YAML manifest (the
// request body). ?dry_run=1 only checks it; ?publish=1 also publishes it;
// ?strict=1 refuses the file when it has warnings (an unknown setting);
// ?tables= names the tables that come with the same change, so that a step
// that uses one is no mistake.
func (s *Server) applyWorkflow(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the file is larger than 1 MiB")
		return
	}
	q := r.URL.Query()
	on := func(k string) bool { return q.Get(k) == "1" || q.Get(k) == "true" }
	coming := strings.Split(q.Get("tables"), ",")
	res, err := s.applyManifest(r, data, coming, on("publish"), on("dry_run"), on("strict"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	status := http.StatusOK
	switch {
	case len(manifest.Errors(res.Problems)) > 0:
		status = http.StatusUnprocessableEntity
	case res.Created && !res.DryRun:
		status = http.StatusCreated
	}
	if res.Workflow != nil {
		wf := s.redactWorkflow(*res.Workflow)
		res.Workflow = &wf
	}
	if res.Published != nil {
		v := s.redactVersion(*res.Published)
		res.Published = &v
	}
	writeJSON(w, status, res)
}

func (s *Server) applyManifest(r *http.Request, data []byte, coming []string, publish, dryRun, strict bool) (ApplyResult, error) {
	ctx, ws := r.Context(), wsID(r)
	res := ApplyResult{DryRun: dryRun, Problems: []manifest.Problem{}}
	m, probs := manifest.Parse(data)
	if strict {
		probs = manifest.Strict(probs)
	}
	res.Problems = append(res.Problems, probs...)
	if m == nil || len(manifest.Errors(probs)) > 0 {
		return res, nil
	}
	fail := func(msg string) (ApplyResult, error) {
		res.Problems = append(res.Problems, manifest.Problem{Message: msg})
		return res, nil
	}

	// Where it goes: the project by name (default: the first), and the
	// workflow by name inside it.
	project, err := s.Store.DefaultProject(ctx, ws)
	if err != nil {
		return res, err
	}
	if m.Project != "" {
		list, err := s.Store.ListProjects(ctx, ws)
		if err != nil {
			return res, err
		}
		var names []string
		found := false
		for _, p := range list {
			names = append(names, p.Name)
			if strings.EqualFold(p.Name, m.Project) || p.ID == m.Project {
				project, found = p.Project, true
			}
		}
		if !found {
			return fail(fmt.Sprintf("there is no project named %q (projects: %s)", m.Project, strings.Join(names, ", ")))
		}
	}
	folder := "" // the file names none: a new workflow goes outside of folders
	if m.Folder != "" {
		folders, err := s.Store.ListFolders(ctx, project.ID)
		if err != nil {
			return res, err
		}
		f, err := domain.FindFolder(folders, m.Folder)
		if errors.Is(err, domain.ErrNotFound) {
			return fail(fmt.Sprintf("there is no folder %q in project %q; create it with: capi workspace folder create", m.Folder, project.Name))
		}
		if err != nil {
			return fail(err.Error())
		}
		folder = f.ID
	}
	wfs, err := s.Store.ListWorkflows(ctx, ws, project.ID)
	if err != nil {
		return res, err
	}
	var existing *domain.Workflow
	for _, sum := range wfs {
		if sum.Name != strings.TrimSpace(m.Workflow) {
			continue
		}
		if existing != nil {
			return fail(fmt.Sprintf("project %q has two workflows named %q; rename one in the panel first", project.Name, m.Workflow))
		}
		wf, err := s.Store.Workflow(ctx, ws, sum.ID)
		if err != nil {
			return res, err
		}
		existing = &wf
	}

	cat, err := s.catalog(ctx, ws)
	if err != nil {
		return res, err
	}
	var old *domain.Graph
	if existing != nil {
		old = &existing.Graph
	}
	g, probs := manifest.Build(m, cat, old)
	if len(manifest.Errors(probs)) == 0 {
		for _, d := range infra.Doubts(g) {
			probs = append(probs, manifest.Problem{Line: m.LineOf(d.Step, d.Field), Step: d.Step, Message: d.Message, Warning: true})
		}
		if s.UserData != nil && len(m.MissingTables(cat, coming)) > 0 {
			tables, err := s.UserData.ListTables(ctx, ws)
			if err != nil {
				return res, err
			}
			for _, t := range tables {
				coming = append(coming, t.Name)
			}
			probs = append(probs, m.MissingTables(cat, coming)...)
		}
	}
	if strict {
		probs = manifest.Strict(probs)
	}
	res.Problems = append(res.Problems, probs...)
	if len(manifest.Errors(probs)) > 0 {
		return res, nil
	}
	errorWorkflow := ""
	if m.Settings != nil && strings.TrimSpace(m.Settings.ErrorWorkflow) != "" {
		id, msg := s.resolveWorkflow(ctx, ws, m.Settings.ErrorWorkflow)
		if msg != "" {
			return fail("settings.error_workflow: " + msg)
		}
		if existing != nil && id == existing.ID {
			return fail("settings.error_workflow: a workflow cannot be its own error workflow")
		}
		errorWorkflow = id
	}

	// allowed says whether the caller may make the change, once it is known
	// that there is one.
	allowed := func() error {
		run := runFrom(r)
		if run == nil || !res.Changed && !res.Publishes {
			return nil
		}
		return run.mayChange(existing, res.Workflow.Name, g)
	}
	if existing == nil {
		res.Created, res.Changed, res.Publishes = true, true, publish
		wf := domain.Workflow{WorkspaceID: ws, ProjectID: project.ID, FolderID: folder, Name: strings.TrimSpace(m.Workflow),
			Description: m.Description, Graph: g, ErrorWorkflowID: errorWorkflow, CreatedBy: userFrom(r).ID}
		res.Workflow = &wf
		if err := allowed(); err != nil {
			return res, err
		}
		if dryRun {
			return res, nil
		}
		if err := s.Store.CreateWorkflow(ctx, &wf); err != nil {
			return res, err
		}
		s.auditWorkflow(r, "workflow.apply", wf, map[string]any{"created": true, "nodes": len(g.Nodes)})
	} else {
		wf := *existing
		before, _ := json.Marshal(wf.Graph)
		after, _ := json.Marshal(g)
		graphChanged := string(before) != string(after)
		metaChanged := wf.Description != m.Description
		settingsChanged := wf.ErrorWorkflowID != errorWorkflow
		moved := folder != "" && wf.FolderID != folder
		res.Changed = graphChanged || metaChanged || settingsChanged || moved
		wf.Graph, wf.Description, wf.ErrorWorkflowID = g, m.Description, errorWorkflow
		if moved {
			wf.FolderID = folder
		}
		res.Workflow = &wf
		// What is published is the steps: a draft that already is needs no new
		// version, and one that is not gets it, even when this file changed nothing.
		var pending []resource.Change
		if res.Publishes = publish && graphChanged; publish && !graphChanged {
			if res.Publishes, pending, err = s.unpublished(ctx, wf); err != nil {
				return res, err
			}
		}
		if err := allowed(); err != nil {
			return res, err
		}
		if dryRun {
			res.Changes = pending
			if res.Changed {
				res.Changes, err = s.workflowChanges(ctx, ws, *existing, wf)
			}
			return res, err
		}
		if graphChanged {
			rev, err := s.Store.SaveWorkflowGraph(ctx, wf.ID, existing.Revision, g)
			if errors.Is(err, domain.ErrConflict) {
				return fail("the workflow changed while applying; run apply again")
			}
			if err != nil {
				return res, err
			}
			wf.Revision = rev
			s.Bus.Publish(eventbus.WorkflowTopic(wf.ID), "workflow.updated", map[string]any{"graph": s.redactGraph(g), "revision": rev, "by": "user", "userId": userFrom(r).ID})
		}
		if metaChanged {
			if err := s.Store.UpdateWorkflowMeta(ctx, wf.ID, wf.Name, wf.Description); err != nil {
				return res, err
			}
		}
		if moved {
			if err := s.Store.MoveWorkflow(ctx, ws, wf.ID, wf.ProjectID, wf.FolderID); err != nil {
				return res, err
			}
		}
		if settingsChanged {
			if err := s.Store.SetErrorWorkflow(ctx, wf.ID, wf.ErrorWorkflowID); err != nil {
				return res, err
			}
		}
		if res.Changed {
			s.auditWorkflow(r, "workflow.apply", wf, map[string]any{"revision": wf.Revision, "nodes": len(g.Nodes)})
		}
	}
	if res.Publishes {
		v, left, err := s.publishWorkflow(r, res.Workflow, "applied from a file", true)
		if err != nil {
			return res, err
		}
		res.Published, res.Released = &v, left
	}
	return res, nil
}

// unpublished reports whether what runs is not what a workflow's draft
// says, and how they differ: it was never published, or its draft changed
// since (applied without publishing, or its publishing was refused). Steps
// moved on the canvas change nothing.
func (s *Server) unpublished(ctx context.Context, wf domain.Workflow) (bool, []resource.Change, error) {
	if wf.PublishedVersionID == nil {
		return true, nil, nil
	}
	if wf.PublishedRevision == wf.Revision {
		return false, nil, nil
	}
	v, err := s.Store.Version(ctx, *wf.PublishedVersionID)
	if err != nil {
		return false, nil, err
	}
	runs := wf
	runs.Graph = v.Graph
	changes, err := s.workflowChanges(ctx, wf.WorkspaceID, runs, wf)
	return len(changes) > 0, changes, err
}

// workflowChanges compares two states of a workflow as their files say them.
func (s *Server) workflowChanges(ctx context.Context, ws string, before, after domain.Workflow) ([]resource.Change, error) {
	a, err := s.exportManifest(ctx, ws, before)
	if err != nil {
		return nil, err
	}
	b, err := s.exportManifest(ctx, ws, after)
	if err != nil {
		return nil, err
	}
	return manifest.Changes(a, b)
}

// resolveWorkflow finds a workflow of the workspace by id or name (names
// must be unique in the workspace to be used).
func (s *Server) resolveWorkflow(ctx context.Context, ws, ref string) (string, string) {
	names, err := s.Store.WorkflowNames(ctx, ws)
	if err != nil {
		return "", err.Error()
	}
	id, err := names.ID(strings.TrimSpace(ref))
	if err != nil {
		return "", err.Error()
	}
	return id, ""
}

// workflowRef gives the id of a workflow named in a request.
func (s *Server) workflowRef(ctx context.Context, ws string) func(ref string) string {
	return func(ref string) string {
		names, err := s.Store.WorkflowNames(ctx, ws)
		if err != nil {
			return ref
		}
		return names.OrSame(ref)
	}
}
