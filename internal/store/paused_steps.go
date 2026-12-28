package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// pausedStepRow is one thing a run that waits remembers: a step it did, or
// the pause it is in (engine/kept.go says what Data holds, as JSON). Rows
// are of the run that started it all, also for the workflows it calls.
type pausedStepRow struct {
	bun.BaseModel `bun:"table:paused_steps"`
	ID            string          `bun:",pk,type:varchar(64)"`
	ExecutionID   string          `bun:",notnull,type:varchar(64)"`
	Path          string          `bun:",notnull,type:text"`
	Data          json.RawMessage `bun:",notnull,type:json"`
	CreatedAt     time.Time       `bun:",notnull"`
}

// pausedBatch is how much is written in one statement, in bytes: a database
// server refuses statements over a limit of its own.
const pausedBatch = 4 << 20

// SavePausedSteps writes what a run remembers of some steps, and forgets
// other rows, all or nothing.
func (s *Store) SavePausedSteps(ctx context.Context, executionID string, put []domain.PausedStep, drop []string) error {
	return s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		if len(drop) > 0 {
			if _, err := tx.NewDelete().Model((*pausedStepRow)(nil)).Where("execution_id = ?", executionID).
				Where("id IN (?)", bun.In(drop)).Exec(ctx); err != nil {
				return err
			}
		}
		for len(put) > 0 {
			var rows []pausedStepRow
			for size := 0; len(put) > 0 && (len(rows) == 0 || size+len(put[0].Data) <= pausedBatch); put = put[1:] {
				size += len(put[0].Data)
				rows = append(rows, pausedStepRow{ID: put[0].ID, ExecutionID: executionID, Path: put[0].Path, Data: put[0].Data, CreatedAt: now()})
			}
			if _, err := tx.NewInsert().Model(&rows).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

// PausedSteps is all a run remembers.
func (s *Store) PausedSteps(ctx context.Context, executionID string) ([]domain.PausedStep, error) {
	var rows []pausedStepRow
	if err := s.rd.NewSelect().Model(&rows).Where("execution_id = ?", executionID).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.PausedStep, len(rows))
	for i, r := range rows {
		out[i] = domain.PausedStep{ID: r.ID, Path: r.Path, Data: r.Data}
	}
	return out, nil
}

// PausedExecutionIDs are the runs that remember something.
func (s *Store) PausedExecutionIDs(ctx context.Context) ([]string, error) {
	var ids []string
	err := s.rd.NewSelect().Model((*pausedStepRow)(nil)).ColumnExpr("DISTINCT execution_id").Order("execution_id ASC").Scan(ctx, &ids)
	return ids, err
}

// DropPausedSteps forgets what a run remembers.
func (s *Store) DropPausedSteps(ctx context.Context, executionID string) error {
	_, err := s.db.NewDelete().Model((*pausedStepRow)(nil)).Where("execution_id = ?", executionID).Exec(ctx)
	return err
}

// DeleteNodeRuns removes the steps stored of a run, which is about to store
// them again.
func (s *Store) DeleteNodeRuns(ctx context.Context, executionID string) error {
	_, err := s.db.NewDelete().Model((*nodeRunRow)(nil)).Where("execution_id = ?", executionID).Exec(ctx)
	return err
}
