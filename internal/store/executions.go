package store

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

const maxErrLen = 8000

func trunc(s string) string {
	if len(s) > maxErrLen {
		return s[:maxErrLen]
	}
	return s
}

func (r *executionRow) toDomain() domain.Execution {
	return domain.Execution{ID: r.ID, WorkspaceID: r.WorkspaceID, WorkflowID: r.WorkflowID, VersionID: r.VersionID,
		Status: domain.ExecStatus(r.Status), Mode: domain.ExecMode(r.Mode), Graph: r.Graph, TriggerData: r.TriggerData,
		StartNode: r.StartNode, Check: r.CheckRun, Error: r.Error, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
		StartedAt: r.StartedAt, FinishedAt: r.FinishedAt}
}

// CreateExecution inserts a queued execution.
func (s *Store) CreateExecution(ctx context.Context, e *domain.Execution) error {
	if e.ID == "" {
		e.ID = domain.NewID()
	}
	e.CreatedAt = now()
	if e.Status == "" {
		e.Status = domain.StatusQueued
	}
	_, err := s.db.NewInsert().Model(&executionRow{ID: e.ID, WorkspaceID: e.WorkspaceID, WorkflowID: e.WorkflowID,
		VersionID: e.VersionID, Status: string(e.Status), Mode: string(e.Mode), Graph: e.Graph, TriggerData: e.TriggerData,
		StartNode: e.StartNode, CheckRun: e.Check, CreatedBy: e.CreatedBy, CreatedAt: e.CreatedAt}).Exec(ctx)
	return err
}

// MarkExecutionRunning flags an execution as started.
func (s *Store) MarkExecutionRunning(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.NewUpdate().Model((*executionRow)(nil)).Set("status = ?", string(domain.StatusRunning)).
		Set("started_at = ?", at.UTC()).Where("id = ?", id).Exec(ctx)
	return err
}

// FinishExecution stores the final status.
func (s *Store) FinishExecution(ctx context.Context, id string, status domain.ExecStatus, errMsg string, at time.Time) error {
	_, err := s.db.NewUpdate().Model((*executionRow)(nil)).Set("status = ?", string(status)).
		Set("error = ?", trunc(errMsg)).Set("finished_at = ?", at.UTC()).Where("id = ?", id).Exec(ctx)
	return err
}

// SaveNodeRuns writes node runs in one batch insert.
func (s *Store) SaveNodeRuns(ctx context.Context, runs []domain.NodeRun) error {
	if len(runs) == 0 {
		return nil
	}
	rows := make([]nodeRunRow, len(runs))
	for i, r := range runs {
		if r.ID == "" {
			r.ID = domain.NewID()
		}
		rows[i] = nodeRunRow{ID: r.ID, ExecutionID: r.ExecutionID, NodeID: r.NodeID, NodeName: r.NodeName,
			Status: string(r.Status), Input: r.Input, Output: r.Output, Error: trunc(r.Error),
			StartedAt: r.StartedAt.UTC(), FinishedAt: r.FinishedAt, DurationMs: r.DurationMs, Logs: r.Logs, CheckPart: r.Check}
	}
	_, err := s.db.NewInsert().Model(&rows).Exec(ctx)
	return err
}

// Execution loads an execution with its node runs.
func (s *Store) Execution(ctx context.Context, workspaceID, id string) (domain.Execution, error) {
	var r executionRow
	q := s.rd.NewSelect().Model(&r).Where("id = ?", id)
	if workspaceID != "" {
		q = q.Where("workspace_id = ?", workspaceID)
	}
	if err := q.Scan(ctx); err != nil {
		return domain.Execution{}, notFound(err)
	}
	e := r.toDomain()
	var runs []nodeRunRow
	if err := s.rd.NewSelect().Model(&runs).Where("execution_id = ?", id).Order("started_at ASC").Scan(ctx); err != nil {
		return e, err
	}
	for _, nr := range runs {
		e.NodeRuns = append(e.NodeRuns, domain.NodeRun{ID: nr.ID, ExecutionID: nr.ExecutionID, NodeID: nr.NodeID,
			NodeName: nr.NodeName, Status: domain.ExecStatus(nr.Status), Input: nr.Input, Output: nr.Output,
			Error: nr.Error, StartedAt: nr.StartedAt, FinishedAt: nr.FinishedAt, DurationMs: nr.took(), Logs: nr.Logs, Check: nr.CheckPart})
	}
	e.Plan = domain.PlanOf(e)
	return e, nil
}

// LastOutputs is what each of these steps gave, by output, the last time it
// worked in one of the latest runs of the workflow. Check runs do not count:
// their steps say what they would do.
func (s *Store) LastOutputs(ctx context.Context, workflowID string, nodeIDs []string) (map[string]map[string][]domain.Item, error) {
	out := map[string]map[string][]domain.Item{}
	if len(nodeIDs) == 0 {
		return out, nil
	}
	var recent []string
	if err := s.rd.NewSelect().Model((*executionRow)(nil)).Column("id").Where("workflow_id = ?", workflowID).Where("check_run = ?", false).
		Order("created_at DESC").Limit(50).Scan(ctx, &recent); err != nil || len(recent) == 0 {
		return out, err
	}
	var seen []nodeRunRow
	if err := s.rd.NewSelect().Model(&seen).Column("id", "node_id").Where("execution_id IN (?)", bun.In(recent)).Where("node_id IN (?)", bun.In(nodeIDs)).
		Where("status = ?", string(domain.StatusSuccess)).Order("started_at DESC").Scan(ctx); err != nil {
		return nil, err
	}
	for _, r := range seen {
		if out[r.NodeID] != nil {
			continue
		}
		var full nodeRunRow
		if err := s.rd.NewSelect().Model(&full).Column("output").Where("id = ?", r.ID).Scan(ctx); err != nil {
			return nil, err
		}
		if out[r.NodeID] = full.Output; full.Output == nil {
			out[r.NodeID] = map[string][]domain.Item{}
		}
	}
	return out, nil
}

// ExecutionFilter narrows ListExecutions.
type ExecutionFilter struct {
	WorkspaceID string
	WorkflowID  string
	Status      string
	Limit       int
	Before      *time.Time
}

// ExecutionSummary is the list view of an execution.
type ExecutionSummary struct {
	ID           string     `json:"id"`
	WorkflowID   string     `json:"workflowId"`
	WorkflowName string     `json:"workflowName"`
	Status       string     `json:"status"`
	Mode         string     `json:"mode"`
	Check        bool       `json:"check,omitempty" bun:"check_run"`
	Error        string     `json:"error,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	StartedAt    *time.Time `json:"startedAt"`
	FinishedAt   *time.Time `json:"finishedAt"`
}

// ListExecutions lists executions, newest first.
func (s *Store) ListExecutions(ctx context.Context, f ExecutionFilter) ([]ExecutionSummary, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	var rows []ExecutionSummary
	q := s.rd.NewSelect().TableExpr("executions AS e").
		ColumnExpr("e.id, e.workflow_id, e.status, e.mode, e.check_run, e.error, e.created_at, e.started_at, e.finished_at").
		ColumnExpr("COALESCE(w.name, '') AS workflow_name").
		Join("LEFT JOIN workflows AS w ON w.id = e.workflow_id").
		Where("e.workspace_id = ?", f.WorkspaceID).Order("e.created_at DESC").Limit(int64(f.Limit))
	if f.WorkflowID != "" {
		q = q.Where("e.workflow_id = ?", f.WorkflowID)
	}
	if f.Status != "" {
		q = q.Where("e.status = ?", f.Status)
	}
	if f.Before != nil {
		q = q.Where("e.created_at < ?", f.Before.UTC())
	}
	if err := q.Scan(ctx, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []ExecutionSummary{}
	}
	return rows, nil
}

// QueuedExecutionIDs returns executions waiting to run (oldest first).
func (s *Store) QueuedExecutionIDs(ctx context.Context) ([]string, error) {
	var ids []string
	err := s.rd.NewSelect().Model((*executionRow)(nil)).Column("id").Where("status = ?", string(domain.StatusQueued)).
		Order("created_at ASC").Scan(ctx, &ids)
	return ids, err
}

// FailInterruptedExecutions marks executions left running by a crash, except
// the ones that go on (see PausedSteps).
func (s *Store) FailInterruptedExecutions(ctx context.Context, except []string) (int64, error) {
	q := s.db.NewUpdate().Model((*executionRow)(nil)).Set("status = ?", string(domain.StatusError)).
		Set("error = ?", "interrupted: the server stopped while this execution was running").
		Set("finished_at = ?", now()).Where("status IN (?)", bun.In([]string{string(domain.StatusRunning), string(domain.StatusWaiting)}))
	if len(except) > 0 {
		q = q.Where("id NOT IN (?)", bun.In(except))
	}
	res, err := q.Exec(ctx)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PurgeExecutions deletes executions older than the cutoff. One that has not
// ended (it may wait for weeks) stays.
func (s *Store) PurgeExecutions(ctx context.Context, before time.Time) error {
	return s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		sub := tx.NewSelect().Model((*executionRow)(nil)).Column("id").Where("created_at < ?", before.UTC()).Where("finished_at IS NOT NULL")
		if _, err := tx.NewDelete().Model((*nodeRunRow)(nil)).Where("execution_id IN (?)", sub).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewDelete().Model((*executionRow)(nil)).Where("created_at < ?", before.UTC()).Where("finished_at IS NOT NULL").Exec(ctx)
		return err
	})
}

// SetExecutionStatus changes the status of an unfinished execution (running
// or waiting while a step is paused).
func (s *Store) SetExecutionStatus(ctx context.Context, id string, status domain.ExecStatus) error {
	_, err := s.db.NewUpdate().Model((*executionRow)(nil)).Set("status = ?", string(status)).
		Where("id = ?", id).Where("finished_at IS NULL").Exec(ctx)
	return err
}

type executionRow struct {
	bun.BaseModel `bun:"table:executions"`
	ID            string         `bun:",pk,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	WorkflowID    string         `bun:",notnull,type:varchar(64)"`
	VersionID     *string        `bun:",type:varchar(64)"`
	Status        string         `bun:",notnull,type:varchar(16)"`
	Mode          string         `bun:",notnull,type:varchar(16)"`
	Graph         domain.Graph   `bun:",type:json"`
	TriggerData   map[string]any `bun:",type:json"`
	StartNode     string         `bun:",notnull,type:varchar(64),default:''"`
	CheckRun      bool           `bun:"check_run,notnull"`
	Error         string         `bun:",notnull,type:text"`
	CreatedBy     string         `bun:",notnull,type:varchar(64),default:''"`
	CreatedAt     time.Time      `bun:",notnull"`
	StartedAt     *time.Time     `bun:",nullzero"`
	FinishedAt    *time.Time     `bun:",nullzero"`
}

type nodeRunRow struct {
	bun.BaseModel `bun:"table:node_runs"`
	ID            string                   `bun:",pk,type:varchar(64)"`
	ExecutionID   string                   `bun:",notnull,type:varchar(64)"`
	NodeID        string                   `bun:",notnull,type:varchar(64)"`
	NodeName      string                   `bun:",notnull,type:varchar(200)"`
	Status        string                   `bun:",notnull,type:varchar(16)"`
	Input         []domain.Item            `bun:",type:json"`
	Output        map[string][]domain.Item `bun:",type:json"`
	Error         string                   `bun:",notnull,type:text"`
	StartedAt     time.Time                `bun:",notnull"`
	FinishedAt    *time.Time               `bun:",nullzero"`
	// No default here, although the column has one: these rows are written
	// several at a time, and on SQLite bun leaves out of them all a column that
	// has its default in the first (a trigger, which takes no time).
	DurationMs int64            `bun:",notnull"`
	Logs       []domain.LogLine `bun:",type:json"`
	CheckPart  string           `bun:"check_part,notnull,type:varchar(16)"`
}

// took is how long the step lasted, in milliseconds. Steps stored up to
// 0.1.79 have none written, and say it with when they began and ended.
func (r nodeRunRow) took() int64 {
	if r.DurationMs == 0 && r.FinishedAt != nil {
		return max(0, r.FinishedAt.Sub(r.StartedAt).Milliseconds())
	}
	return r.DurationMs
}
