package store

import (
	"context"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type auditRow struct {
	bun.BaseModel `bun:"table:audit_log"`
	ID            string         `bun:",pk,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64),default:''"`
	ProjectID     string         `bun:",notnull,type:varchar(64),default:''"`
	WorkflowID    string         `bun:",notnull,type:varchar(64),default:''"`
	ExecutionID   string         `bun:",notnull,type:varchar(64),default:''"`
	UserID        string         `bun:",notnull,type:varchar(64),default:''"`
	Actor         string         `bun:",notnull,type:varchar(16)"`
	TargetName    string         `bun:",notnull,type:varchar(200),default:''"`
	IP            string         `bun:",notnull,type:varchar(64),default:''"`
	Via           string         `bun:",notnull,type:varchar(16),default:''"`
	Action        string         `bun:",notnull,type:varchar(64)"`
	Target        string         `bun:",notnull,type:varchar(200),default:''"`
	Details       map[string]any `bun:",type:json"`
	CreatedAt     time.Time      `bun:",notnull"`
}

// Audit records an auditable action. Failures are returned but callers
// Audit records an event. When only the workflow is known, its project is
// looked up so the event shows in the project's activity.
func (s *Store) Audit(ctx context.Context, ev domain.AuditEvent) error {
	if ev.WorkflowID != "" && (ev.ProjectID == "" || ev.Actor == domain.ActorWorkflow) {
		var w workflowRow
		if err := s.rd.NewSelect().Model(&w).Column("project_id", "name").Where("id = ?", ev.WorkflowID).Scan(ctx); err == nil {
			if ev.ProjectID == "" {
				ev.ProjectID = w.ProjectID
			}
			if ev.TargetName == "" && (ev.Target == "" || ev.Target == ev.WorkflowID) {
				ev.TargetName = w.Name
			}
			if ev.Actor == domain.ActorWorkflow {
				if ev.Details == nil {
					ev.Details = map[string]any{}
				}
				ev.Details["workflow"] = w.Name
			}
		}
	}
	if ev.Actor == "" {
		ev.Actor = domain.ActorUser
	}
	_, err := s.db.NewInsert().Model(&auditRow{ID: domain.NewID(), WorkspaceID: ev.WorkspaceID, ProjectID: ev.ProjectID,
		WorkflowID: ev.WorkflowID, ExecutionID: ev.ExecutionID, UserID: ev.UserID, Actor: ev.Actor, Action: ev.Action,
		Target: ev.Target, TargetName: truncName(ev.TargetName), IP: ev.IP, Via: ev.Via, Details: ev.Details, CreatedAt: now()}).Exec(ctx)
	return err
}

func truncName(s string) string {
	if len(s) > 200 {
		return s[:200]
	}
	return s
}

// AuditEntry is kept as the list type for older callers.
type AuditEntry = domain.AuditEvent

// ListAudit returns events matching q, newest first, with user names.
func (s *Store) ListAudit(ctx context.Context, q domain.AuditQuery) ([]domain.AuditEvent, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 200
	}
	var rows []auditRow
	sel := s.rd.NewSelect().Model(&rows).Where("workspace_id = ?", q.WorkspaceID)
	if q.ProjectID != "" {
		sel = sel.Where("project_id = ?", q.ProjectID)
	}
	if q.WorkflowID != "" {
		sel = sel.Where("workflow_id = ?", q.WorkflowID)
	}
	if q.Actor != "" {
		sel = sel.Where("actor = ?", q.Actor)
	}
	if q.ActionPrefix != "" {
		sel = sel.WhereGroup(" AND ", func(g *bun.SelectQuery) *bun.SelectQuery {
			for _, p := range strings.Split(q.ActionPrefix, ",") {
				g = g.WhereOr("action LIKE ?", strings.TrimSpace(p)+"%")
			}
			return g
		})
	}
	if !q.Before.IsZero() {
		sel = sel.Where("created_at < ?", q.Before)
	}
	if err := sel.Order("created_at DESC").Limit(int64(q.Limit)).Scan(ctx); err != nil {
		return nil, err
	}
	names := map[string]string{}
	out := make([]domain.AuditEvent, len(rows))
	for i, r := range rows {
		if _, ok := names[r.UserID]; !ok && r.UserID != "" {
			var u userRow
			if err := s.rd.NewSelect().Model(&u).Column("name").Where("id = ?", r.UserID).Scan(ctx); err == nil {
				names[r.UserID] = u.Name
			}
		}
		out[i] = domain.AuditEvent{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, WorkflowID: r.WorkflowID,
			ExecutionID: r.ExecutionID, UserID: r.UserID, UserName: names[r.UserID], Actor: r.Actor, Action: r.Action,
			Target: r.Target, TargetName: r.TargetName, IP: r.IP, Via: r.Via, Details: r.Details, CreatedAt: r.CreatedAt}
	}
	return out, nil
}
