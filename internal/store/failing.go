package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// Failing describes a workflow whose runs keep failing: every one of the
// published version since the last run that worked.
type Failing struct {
	Runs        int       `json:"runs"` // failed runs in a row
	Since       time.Time `json:"since"`
	LastAt      time.Time `json:"lastAt"`
	ExecutionID string    `json:"executionId,omitempty"` // the last one
	Error       string    `json:"error,omitempty"`
	// Check: what fails is looking for news (a feed, a mailbox, a module's
	// trigger), so there were no runs.
	Check bool `json:"check,omitempty"`
	// NextTry is set while a schedule waits longer than usual because of it.
	NextTry *time.Time `json:"nextTry,omitempty"`
}

// FailingAlert is how many failed runs in a row are worth telling people.
const FailingAlert = 3

// maxFailingError bounds the message repeated in lists; the run has it whole.
const maxFailingError = 300

// FailureStreak counts the failed runs in a row of a published version. A
// run that worked ends the streak, a test in the editor included; publishing
// starts another, since the version is new. With startNode, only the runs of
// that schedule (and tests) count. Runs still going, canceled ones and check
// runs say nothing.
func (s *Store) FailureStreak(ctx context.Context, workflowID, versionID, startNode string) (Failing, error) {
	of := func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.Where("workflow_id = ?", workflowID).Where("check_run = ?", false)
	}
	var f Failing
	var ok executionRow
	q := of(s.rd.NewSelect().Model(&ok).Column("id")).Where("status = ?", string(domain.StatusSuccess))
	if startNode != "" {
		q = q.Where("(mode = ? OR (mode = ? AND start_node = ?))", string(domain.ModeManual), string(domain.ModeSchedule), startNode)
	}
	if err := q.Order("created_at DESC").Limit(1).Scan(ctx); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return f, err
	}
	failed := func(row *executionRow) *bun.SelectQuery {
		// Ids grow with time, so they compare as the runs were created.
		q := of(s.rd.NewSelect().Model(row).Column("id", "created_at", "error")).
			Where("version_id = ?", versionID).Where("status = ?", string(domain.StatusError)).Where("id > ?", ok.ID)
		if startNode != "" {
			q = q.Where("mode = ?", string(domain.ModeSchedule)).Where("start_node = ?", startNode)
		}
		return q
	}
	n, err := failed((*executionRow)(nil)).Count(ctx)
	if err != nil || n == 0 {
		return f, err
	}
	var first, last executionRow
	if err := failed(&last).Order("created_at DESC").Limit(1).Scan(ctx); err != nil {
		return f, err
	}
	if err := failed(&first).Order("created_at ASC").Limit(1).Scan(ctx); err != nil {
		return f, err
	}
	msg := []rune(last.Error)
	if len(msg) > maxFailingError {
		msg = append(msg[:maxFailingError], '…')
	}
	return Failing{Runs: int(n), Since: first.CreatedAt, LastAt: last.CreatedAt, ExecutionID: last.ID, Error: string(msg)}, nil
}

// FailingOf is the streak worth showing of a workflow, or nil.
func (s *Store) FailingOf(ctx context.Context, workflowID string, active bool, versionID *string) *Failing {
	if !active || versionID == nil {
		return nil
	}
	f, err := s.FailureStreak(ctx, workflowID, *versionID, "")
	if err != nil || f.Runs < FailingAlert {
		return nil
	}
	return &f
}
