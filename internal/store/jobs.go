package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type jobRow struct {
	bun.BaseModel `bun:"table:jobs"`
	ID            string     `bun:",pk,type:varchar(64)"`
	WorkspaceID   string     `bun:",notnull,type:varchar(64)"`
	ProjectID     string     `bun:",notnull,type:varchar(64),default:''"`
	Name          string     `bun:",notnull,type:varchar(64)"`
	Spec          domain.Job `bun:",type:json"`
	CreatedAt     time.Time  `bun:",notnull"`
	UpdatedAt     time.Time  `bun:",notnull"`
}

func (r *jobRow) toDomain() domain.Job {
	j := r.Spec
	j.ID, j.WorkspaceID, j.ProjectID, j.Name = r.ID, r.WorkspaceID, r.ProjectID, r.Name
	j.CreatedAt, j.UpdatedAt = r.CreatedAt, r.UpdatedAt
	if j.HistoryLimit == 0 {
		j.HistoryLimit = domain.DefaultJobHistory
	}
	return j
}

// SaveJob creates or replaces a job (by workspace and name).
func (s *Store) SaveJob(ctx context.Context, j domain.Job) (domain.Job, error) {
	if err := j.Normalize(); err != nil {
		return domain.Job{}, err
	}
	var out domain.Job
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var cur jobRow
		err := tx.NewSelect().Model(&cur).Where("workspace_id = ? AND name = ?", j.WorkspaceID, j.Name).Scan(ctx)
		t := now()
		isNew := errors.Is(err, sql.ErrNoRows)
		switch {
		case isNew:
			j.ID, j.CreatedAt = domain.NewID(), t
		case err != nil:
			return err
		default:
			j.ID, j.CreatedAt, j.CreatedBy = cur.ID, cur.CreatedAt, cur.Spec.CreatedBy
			if j.ProjectID == "" {
				j.ProjectID = cur.ProjectID
			}
		}
		if err := claimVolumes(ctx, tx, j.WorkspaceID, j.ProjectID, j.Volumes); err != nil {
			return err
		}
		j.UpdatedAt = t
		row := jobRow{ID: j.ID, WorkspaceID: j.WorkspaceID, ProjectID: j.ProjectID, Name: j.Name, Spec: j, CreatedAt: j.CreatedAt, UpdatedAt: t}
		if isNew {
			_, err = tx.NewInsert().Model(&row).Exec(ctx)
		} else {
			_, err = tx.NewUpdate().Model(&row).WherePK().Exec(ctx)
		}
		if err == nil {
			err = setCredentialRefs(ctx, tx, j.WorkspaceID, "job", j.ID, j.Name, j.Connections())
		}
		out = row.toDomain()
		return err
	})
	return out, err
}

// Jobs lists jobs of one workspace, or of all when empty.
func (s *Store) Jobs(ctx context.Context, workspaceID string) ([]domain.Job, error) {
	var rows []jobRow
	q := s.rd.NewSelect().Model(&rows).Order("name ASC")
	if workspaceID != "" {
		q = q.Where("workspace_id = ?", workspaceID)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Job, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

// Job finds one by id or name.
func (s *Store) Job(ctx context.Context, workspaceID, idOrName string) (domain.Job, error) {
	var r jobRow
	err := s.rd.NewSelect().Model(&r).Where("workspace_id = ? AND (id = ? OR name = ?)", workspaceID, idOrName, idOrName).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Job{}, domain.ErrNotFound
	}
	return r.toDomain(), err
}

// DeleteJob removes a job and its run history.
func (s *Store) DeleteJob(ctx context.Context, workspaceID, id string) error {
	if err := deleteOne(ctx, s.db.NewDelete().Model((*jobRow)(nil)).Where("workspace_id = ? AND id = ?", workspaceID, id)); err != nil {
		return err
	}
	if _, err := s.db.NewDelete().Model((*jobRunRow)(nil)).Where("job_id = ?", id).Exec(ctx); err != nil {
		return err
	}
	return clearCredentialRefs(ctx, s.db, id)
}

type jobRunRow struct {
	bun.BaseModel `bun:"table:job_runs"`
	ID            string     `bun:",pk,type:varchar(64)"`
	JobID         string     `bun:",notnull,type:varchar(64)"`
	WorkspaceID   string     `bun:",notnull,type:varchar(64)"`
	Trigger       string     `bun:",notnull,type:varchar(16)"`
	Status        string     `bun:",notnull,type:varchar(16)"`
	ExitCode      int        `bun:",notnull,default:0"`
	Error         string     `bun:",notnull,type:text"`
	Output        string     `bun:",notnull,type:text"`
	StartedAt     time.Time  `bun:",notnull"`
	FinishedAt    *time.Time `bun:",nullzero"`
	Attempt       int        `bun:",notnull,default:1"`
	Attempts      int        `bun:",notnull,default:1"`
	RetryOf       string     `bun:",notnull,type:varchar(64),default:''"`
	RetryAt       *time.Time `bun:",nullzero"`
}

func (r jobRunRow) toDomain() domain.JobRun {
	return domain.JobRun{ID: r.ID, JobID: r.JobID, WorkspaceID: r.WorkspaceID, Trigger: r.Trigger, Status: r.Status,
		ExitCode: r.ExitCode, Error: r.Error, Output: r.Output, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt,
		Attempt: r.Attempt, Attempts: r.Attempts, RetryOf: r.RetryOf, RetryAt: r.RetryAt}
}

// SaveJobRun inserts a run (empty ID) or updates it.
func (s *Store) SaveJobRun(ctx context.Context, run domain.JobRun) (domain.JobRun, error) {
	row := jobRunRow{ID: run.ID, JobID: run.JobID, WorkspaceID: run.WorkspaceID, Trigger: run.Trigger, Status: run.Status,
		ExitCode: run.ExitCode, Error: run.Error, Output: run.Output, StartedAt: run.StartedAt, FinishedAt: run.FinishedAt,
		Attempt: max(run.Attempt, 1), Attempts: max(run.Attempts, run.Attempt, 1), RetryOf: run.RetryOf, RetryAt: run.RetryAt}
	var err error
	if row.ID == "" {
		row.ID = domain.NewID()
		if row.StartedAt.IsZero() {
			row.StartedAt = now()
		}
		_, err = s.db.NewInsert().Model(&row).Exec(ctx)
	} else {
		_, err = s.db.NewUpdate().Model(&row).WherePK().Exec(ctx)
	}
	return row.toDomain(), err
}

// JobRuns lists a job's latest runs, newest first.
func (s *Store) JobRuns(ctx context.Context, jobID string, limit int) ([]domain.JobRun, error) {
	var rows []jobRunRow
	if err := s.rd.NewSelect().Model(&rows).Where("job_id = ?", jobID).Order("started_at DESC").Limit(int64(limit)).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.JobRun, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

// JobRun returns one run of a job.
func (s *Store) JobRun(ctx context.Context, jobID, id string) (domain.JobRun, error) {
	var r jobRunRow
	err := s.rd.NewSelect().Model(&r).Where("job_id = ? AND id = ?", jobID, id).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.JobRun{}, domain.ErrNotFound
	}
	return r.toDomain(), err
}

// FailRunningJobRuns marks runs left "running" by a previous process as failed.
func (s *Store) FailRunningJobRuns(ctx context.Context) error {
	t := now()
	_, err := s.db.NewUpdate().Model((*jobRunRow)(nil)).Set("status = ?", "error").Set("error = ?", "capivaraflow stopped while the job ran").
		Set("finished_at = ?", t).Where("status = ?", "running").Exec(ctx)
	if err != nil {
		return err
	}
	return s.dropPendingRetries(ctx)
}

// dropPendingRetries clears the retry time of failed attempts whose next
// attempt never started: the wait between attempts lives in memory, so a
// restart drops it, and the run must not look as if it will be tried again.
func (s *Store) dropPendingRetries(ctx context.Context) error {
	var rows []jobRunRow
	if err := s.rd.NewSelect().Model(&rows).Column("id", "retry_of", "attempt", "retry_at").
		Where("retry_at IS NOT NULL OR attempt > 1").Scan(ctx); err != nil {
		return err
	}
	root := func(r jobRunRow) string {
		if r.RetryOf != "" {
			return r.RetryOf
		}
		return r.ID
	}
	seen := map[string]bool{}
	for _, r := range rows {
		seen[fmt.Sprintf("%s/%d", root(r), r.Attempt)] = true
	}
	var ids []string
	for _, r := range rows {
		if r.RetryAt != nil && !seen[fmt.Sprintf("%s/%d", root(r), r.Attempt+1)] {
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := s.db.NewUpdate().Model((*jobRunRow)(nil)).Set("retry_at = NULL").Where("id IN (?)", bun.In(ids)).Exec(ctx)
	return err
}

// PruneJobRuns keeps the newest keep runs of a job.
func (s *Store) PruneJobRuns(ctx context.Context, jobID string, keep int) error {
	var old []jobRunRow
	if err := s.rd.NewSelect().Model(&old).Column("id").Where("job_id = ?", jobID).Order("started_at DESC").Offset(int64(keep)).Limit(1000).Scan(ctx); err != nil || len(old) == 0 {
		return err
	}
	ids := make([]string, len(old))
	for i, r := range old {
		ids[i] = r.ID
	}
	_, err := s.db.NewDelete().Model((*jobRunRow)(nil)).Where("id IN (?)", bun.In(ids)).Exec(ctx)
	return err
}
