package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// triggerStateRow is what a polling trigger remembers between checks (the
// ids of the feed entries it already saw), per workflow and step.
type triggerStateRow struct {
	bun.BaseModel `bun:"table:trigger_states"`
	WorkflowID    string         `bun:",pk,type:varchar(64)"`
	NodeID        string         `bun:",pk,type:varchar(64)"`
	State         map[string]any `bun:",type:json"`
	UpdatedAt     time.Time      `bun:",notnull"`
}

// TriggerState loads what a trigger step remembers (nil when nothing yet).
func (s *Store) TriggerState(ctx context.Context, workflowID, nodeID string) (map[string]any, error) {
	var r triggerStateRow
	err := s.db.NewSelect().Model(&r).Where("workflow_id = ?", workflowID).Where("node_id = ?", nodeID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.State, nil
}

// SaveTriggerState replaces what a trigger step remembers.
func (s *Store) SaveTriggerState(ctx context.Context, workflowID, nodeID string, state map[string]any) error {
	r := triggerStateRow{WorkflowID: workflowID, NodeID: nodeID, State: state, UpdatedAt: now()}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*triggerStateRow)(nil)).Where("workflow_id = ?", workflowID).
			Where("node_id = ?", nodeID).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewInsert().Model(&r).Exec(ctx)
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

// SetErrorWorkflow names the workflow called when a run of this one fails.
func (s *Store) SetErrorWorkflow(ctx context.Context, id, errorWorkflowID string) error {
	_, err := s.db.NewUpdate().Model((*workflowRow)(nil)).Set("error_workflow_id = ?", errorWorkflowID).
		Set("updated_at = ?", now()).Where("id = ?", id).Exec(ctx)
	return err
}
