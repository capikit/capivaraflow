package agent

import (
	"encoding/json"
	"fmt"

	"capivaraflow/internal/domain"
)

// AppGuide teaches a model how to describe an app; the MCP endpoint uses
// it too.
const AppGuide = domain.AppGuide

func (r *run) listApps(map[string]any) (any, error) {
	list, err := r.a.store.ListApps(r.ctx, r.wsID)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(list))
	for _, a := range list {
		blocks := 0
		for _, p := range a.Pages {
			blocks += len(p.AllBlocks())
		}
		out = append(out, map[string]any{"id": a.ID, "name": a.Name, "slug": a.Slug, "address": r.a.link("/apps/" + a.ID),
			"access": a.Access, "pages": len(a.Pages), "blocks": blocks})
	}
	return map[string]any{"apps": out}, nil
}

func (r *run) getApp(in map[string]any) (any, error) {
	a, err := r.a.store.App(r.ctx, r.wsID, s(in, "app"))
	if err != nil {
		return nil, fmt.Errorf("app %q not found", s(in, "app"))
	}
	return a, nil
}

func (r *run) saveApp(in map[string]any) (any, error) {
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	var a domain.App
	b, _ := json.Marshal(in["app"])
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("app: %w (app_guide says how an app is written)", err)
	}
	// Replace the app with this id or slug, if there is one.
	a.WorkspaceID = r.wsID
	key := a.ID
	if key == "" {
		key = a.Slug
	}
	if key == "" {
		key = domain.SlugOf(a.Name)
	}
	project, err := r.projectID(in)
	if err != nil {
		return nil, err
	}
	a.ProjectID = project
	action := "app.create"
	if cur, err := r.a.store.App(r.ctx, r.wsID, key); err == nil {
		a.ID, action = cur.ID, "app.update"
		if project == "" {
			a.ProjectID = cur.ProjectID
		}
	} else {
		a.ID, a.CreatedBy = "", r.user.ID
	}
	out, err := r.a.store.SaveApp(r.ctx, a)
	if err != nil {
		return nil, fmt.Errorf("%w (app_guide says how an app is written)", err)
	}
	_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
		Action: action, Target: out.ID, TargetName: out.Name, Via: "assistant", Details: map[string]any{"slug": out.Slug, "access": out.Access}})
	blocks := 0
	for _, p := range out.Pages {
		blocks += len(p.AllBlocks())
	}
	return map[string]any{"saved": out.Slug, "id": out.ID, "address": r.a.link("/apps/" + out.ID), "editor": r.a.link("/apps/" + out.ID + "/edit"),
		"access": out.Access, "pages": len(out.Pages), "blocks": blocks}, nil
}
