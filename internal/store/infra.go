package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// Routes and jobs: the infrastructure resources besides services.

type routeRow struct {
	bun.BaseModel `bun:"table:routes"`
	ID            string       `bun:",pk,type:varchar(64)"`
	WorkspaceID   string       `bun:",notnull,type:varchar(64)"`
	ProjectID     string       `bun:",notnull,type:varchar(64),default:''"`
	Name          string       `bun:",notnull,type:varchar(64)"`
	Host          string       `bun:",notnull,type:varchar(255),default:''"`
	Path          string       `bun:",notnull,type:varchar(255)"`
	Spec          domain.Route `bun:",type:json"`
	CreatedAt     time.Time    `bun:",notnull"`
	UpdatedAt     time.Time    `bun:",notnull"`
}

func (r *routeRow) toDomain() domain.Route {
	o := r.Spec
	o.ID, o.WorkspaceID, o.ProjectID, o.Name, o.Host, o.Path = r.ID, r.WorkspaceID, r.ProjectID, r.Name, r.Host, r.Path
	o.CreatedAt, o.UpdatedAt = r.CreatedAt, r.UpdatedAt
	return o
}

// SaveRoute creates or replaces a route (by workspace and name). Host and
// path are unique across the server, since every workspace shares it.
func (s *Store) SaveRoute(ctx context.Context, rt domain.Route) (domain.Route, error) {
	if err := rt.Normalize(); err != nil {
		return domain.Route{}, err
	}
	var out domain.Route
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var taken routeRow
		err := tx.NewSelect().Model(&taken).Where("host = ? AND path = ?", rt.Host, rt.Path).Limit(1).Scan(ctx)
		if err == nil && !(taken.WorkspaceID == rt.WorkspaceID && taken.Name == rt.Name) {
			return domain.Invalid("path", fmt.Sprintf("another route already answers %s%s", rt.Host, rt.Path))
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var cur routeRow
		err = tx.NewSelect().Model(&cur).Where("workspace_id = ? AND name = ?", rt.WorkspaceID, rt.Name).Scan(ctx)
		t := now()
		isNew := errors.Is(err, sql.ErrNoRows)
		switch {
		case isNew:
			rt.ID, rt.CreatedAt = domain.NewID(), t
		case err != nil:
			return err
		default:
			rt.ID, rt.CreatedAt, rt.CreatedBy = cur.ID, cur.CreatedAt, cur.Spec.CreatedBy
			if rt.ProjectID == "" {
				rt.ProjectID = cur.ProjectID
			}
		}
		rt.UpdatedAt = t
		row := routeRow{ID: rt.ID, WorkspaceID: rt.WorkspaceID, ProjectID: rt.ProjectID, Name: rt.Name, Host: rt.Host, Path: rt.Path,
			Spec: rt, CreatedAt: rt.CreatedAt, UpdatedAt: t}
		if isNew {
			_, err = tx.NewInsert().Model(&row).Exec(ctx)
		} else {
			_, err = tx.NewUpdate().Model(&row).WherePK().Exec(ctx)
		}
		out = row.toDomain()
		return err
	})
	return out, err
}

// Routes lists routes of one workspace, or of all when empty.
func (s *Store) Routes(ctx context.Context, workspaceID string) ([]domain.Route, error) {
	var rows []routeRow
	q := s.db.NewSelect().Model(&rows).Order("name ASC")
	if workspaceID != "" {
		q = q.Where("workspace_id = ?", workspaceID)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Route, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, s.fillAppIDs(ctx, out)
}

// fillAppIDs sets AppID on the routes that point to an app.
func (s *Store) fillAppIDs(ctx context.Context, routes []domain.Route) error {
	var apps []appRow
	for i := range routes {
		if routes[i].App == "" {
			continue
		}
		if apps == nil {
			if err := s.db.NewSelect().Model(&apps).Column("id", "workspace_id", "slug").Scan(ctx); err != nil {
				return err
			}
			apps = append(apps, appRow{})
		}
		for _, a := range apps {
			if a.WorkspaceID == routes[i].WorkspaceID && a.Slug == routes[i].App {
				routes[i].AppID = a.ID
			}
		}
	}
	return nil
}

// Route finds one by id or name.
func (s *Store) Route(ctx context.Context, workspaceID, idOrName string) (domain.Route, error) {
	var r routeRow
	err := s.db.NewSelect().Model(&r).Where("workspace_id = ? AND (id = ? OR name = ?)", workspaceID, idOrName, idOrName).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Route{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Route{}, err
	}
	out := []domain.Route{r.toDomain()}
	return out[0], s.fillAppIDs(ctx, out)
}

// DeleteRoute removes a route.
func (s *Store) DeleteRoute(ctx context.Context, workspaceID, id string) error {
	return deleteOne(ctx, s.db.NewDelete().Model((*routeRow)(nil)).Where("workspace_id = ? AND id = ?", workspaceID, id))
}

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
	q := s.db.NewSelect().Model(&rows).Order("name ASC")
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
	err := s.db.NewSelect().Model(&r).Where("workspace_id = ? AND (id = ? OR name = ?)", workspaceID, idOrName, idOrName).Limit(1).Scan(ctx)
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
	if err := s.db.NewSelect().Model(&rows).Where("job_id = ?", jobID).Order("started_at DESC").Limit(int64(limit)).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.JobRun, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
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
	if err := s.db.NewSelect().Model(&rows).Column("id", "retry_of", "attempt", "retry_at").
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
	if err := s.db.NewSelect().Model(&old).Column("id").Where("job_id = ?", jobID).Order("started_at DESC").Offset(int64(keep)).Limit(1000).Scan(ctx); err != nil || len(old) == 0 {
		return err
	}
	ids := make([]string, len(old))
	for i, r := range old {
		ids[i] = r.ID
	}
	_, err := s.db.NewDelete().Model((*jobRunRow)(nil)).Where("id IN (?)", bun.In(ids)).Exec(ctx)
	return err
}

// volumeRow records which workspace a named volume belongs to, so one
// workspace cannot mount another's files and unused volumes stay listed.
type volumeRow struct {
	bun.BaseModel `bun:"table:volumes"`
	Name          string    `bun:",pk,type:varchar(128)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	ProjectID     string    `bun:",nullzero,type:varchar(64)"` // empty: no project
	CreatedAt     time.Time `bun:",notnull"`
}

// claimVolumes records the named volumes (not host paths) as the
// workspace's, and refuses names another workspace owns. A volume seen for
// the first time goes into projectID, the project of what mounts it.
func claimVolumes(ctx context.Context, db bun.IDB, workspaceID, projectID string, vols []domain.ServiceVolume) error {
	for _, v := range vols {
		if v.Source == "" || strings.HasPrefix(v.Source, "/") {
			continue
		}
		var cur volumeRow
		err := db.NewSelect().Model(&cur).Where("name = ?", v.Source).Scan(ctx)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if _, err := db.NewInsert().Model(&volumeRow{Name: v.Source, WorkspaceID: workspaceID, ProjectID: projectID, CreatedAt: now()}).Exec(ctx); err != nil {
				return err
			}
		case err != nil:
			return err
		case cur.WorkspaceID != workspaceID:
			return domain.Invalid("volumes", fmt.Sprintf("the volume name %q is taken; pick another", v.Source))
		}
	}
	return nil
}

// ClaimVolumes records volume names as the workspace's, for containers a
// workflow step starts; it refuses a name another workspace owns.
func (s *Store) ClaimVolumes(ctx context.Context, workspaceID string, names []string) error {
	vols := make([]domain.ServiceVolume, 0, len(names))
	for _, n := range names {
		vols = append(vols, domain.ServiceVolume{Source: n})
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return claimVolumes(ctx, tx, workspaceID, "", vols)
	})
}

// Volumes lists the names of a workspace's volumes.
func (s *Store) Volumes(ctx context.Context, workspaceID string) ([]string, error) {
	var names []string
	err := s.db.NewSelect().Model((*volumeRow)(nil)).Column("name").Where("workspace_id = ?", workspaceID).Order("name ASC").Scan(ctx, &names)
	return names, err
}

// VolumeEntry is a named volume of a workspace and the project it is in.
type VolumeEntry struct {
	Name      string `json:"name"`
	ProjectID string `json:"projectId"`
}

// VolumeEntries lists a workspace's volumes with their project.
func (s *Store) VolumeEntries(ctx context.Context, workspaceID string) ([]VolumeEntry, error) {
	var rows []volumeRow
	if err := s.db.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID).Order("name ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]VolumeEntry, len(rows))
	for i, r := range rows {
		out[i] = VolumeEntry{Name: r.Name, ProjectID: r.ProjectID}
	}
	return out, nil
}

// ForgetVolume drops a workspace's claim on a volume.
func (s *Store) ForgetVolume(ctx context.Context, workspaceID, name string) error {
	return deleteOne(ctx, s.db.NewDelete().Model((*volumeRow)(nil)).Where("workspace_id = ? AND name = ?", workspaceID, name))
}

func deleteOne(ctx context.Context, q *bun.DeleteQuery) error {
	res, err := q.Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}
