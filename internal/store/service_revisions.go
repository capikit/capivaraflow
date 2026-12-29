package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// serviceRevisionRow is one numbered definition of an application (see
// domain/revision.go). The spec holds what the services row holds: secret
// references only, never values.
type serviceRevisionRow struct {
	bun.BaseModel `bun:"table:service_revisions"`
	ID            string         `bun:",pk,type:varchar(64)"`
	ServiceID     string         `bun:",notnull,type:varchar(64)"`
	WorkspaceID   string         `bun:",notnull,type:varchar(64)"`
	Number        int            `bun:",notnull"`
	Spec          domain.Service `bun:",type:json"`
	Template      string         `bun:",notnull,type:varchar(64)"`
	Source        string         `bun:",notnull,type:varchar(32)"`
	Actor         string         `bun:",notnull,type:varchar(64)"`
	Changes       []string       `bun:",type:json"`
	RestoredFrom  int            `bun:",notnull"`
	State         string         `bun:",notnull,type:varchar(16)"`
	Reason        string         `bun:",notnull,type:text"`
	ImageID       string         `bun:",notnull,type:varchar(80)"`
	CreatedAt     time.Time      `bun:",notnull"`
	UpdatedAt     time.Time      `bun:",notnull"`
}

func (r *serviceRevisionRow) toDomain() domain.ServiceRevision {
	changes := r.Changes
	if changes == nil {
		changes = []string{}
	}
	return domain.ServiceRevision{ID: r.ID, ServiceID: r.ServiceID, WorkspaceID: r.WorkspaceID, Number: r.Number, Spec: r.Spec,
		Template: r.Template, Source: r.Source, Actor: r.Actor, Changes: changes, RestoredFrom: r.RestoredFrom, State: r.State,
		Reason: r.Reason, ImageID: r.ImageID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// recordRevision stores svc (already given its next number) as a revision,
// inside the transaction that saves it: the older revision with the same
// template goes (a rollback reuses it under a new number, as Kubernetes
// does with a ReplicaSet), and only the newest RevisionsKept stay.
func recordRevision(ctx context.Context, tx bun.IDB, prev *domain.Service, svc domain.Service, info domain.RevisionInfo, t time.Time) error {
	tmpl := svc.TemplateHash()
	changes := []string{}
	if prev != nil {
		changes = domain.ChangedFields(*prev, svc)
	}
	if info.Source == "" {
		info.Source = domain.RevisionAPI
	}
	if _, err := tx.NewDelete().Model((*serviceRevisionRow)(nil)).Where("service_id = ? AND template = ?", svc.ID, tmpl).Exec(ctx); err != nil {
		return err
	}
	row := serviceRevisionRow{ID: domain.NewID(), ServiceID: svc.ID, WorkspaceID: svc.WorkspaceID, Number: svc.Revision, Spec: svc,
		Template: tmpl, Source: info.Source, Actor: info.Actor, Changes: changes, RestoredFrom: info.RestoredFrom,
		State: domain.RolloutProgressing, Reason: info.Reason, ImageID: info.ImageID, CreatedAt: t, UpdatedAt: t}
	if _, err := tx.NewInsert().Model(&row).Exec(ctx); err != nil {
		return err
	}
	var keep []int
	if err := tx.NewSelect().Model((*serviceRevisionRow)(nil)).Column("number").Where("service_id = ?", svc.ID).
		Order("number DESC").Limit(domain.RevisionsKept).Scan(ctx, &keep); err != nil {
		return err
	}
	if len(keep) == domain.RevisionsKept {
		_, err := tx.NewDelete().Model((*serviceRevisionRow)(nil)).Where("service_id = ? AND number < ?", svc.ID, keep[len(keep)-1]).Exec(ctx)
		return err
	}
	return nil
}

// nextRevision is the number the next revision of a service gets.
func nextRevision(ctx context.Context, tx bun.IDB, serviceID string, current int) (int, error) {
	var max sql.NullInt64
	if err := tx.NewSelect().Model((*serviceRevisionRow)(nil)).ColumnExpr("MAX(number)").Where("service_id = ?", serviceID).Scan(ctx, &max); err != nil {
		return 0, err
	}
	n := int(max.Int64)
	if current > n {
		n = current
	}
	return n + 1, nil
}

// ServiceRevisions lists an application's kept revisions, newest first.
func (s *Store) ServiceRevisions(ctx context.Context, serviceID string) ([]domain.ServiceRevision, error) {
	var rows []serviceRevisionRow
	if err := s.rd.NewSelect().Model(&rows).Where("service_id = ?", serviceID).Order("number DESC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.ServiceRevision, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

// ServiceRevision returns one revision of an application by number.
func (s *Store) ServiceRevision(ctx context.Context, serviceID string, number int) (domain.ServiceRevision, error) {
	var r serviceRevisionRow
	err := s.rd.NewSelect().Model(&r).Where("service_id = ? AND number = ?", serviceID, number).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ServiceRevision{}, domain.ErrNotFound
	}
	return r.toDomain(), err
}

// SetRevisionState records how a revision's rollout went; an empty reason
// keeps the one it has (an automatic rollback's).
func (s *Store) SetRevisionState(ctx context.Context, serviceID string, number int, state, reason string) error {
	q := s.db.NewUpdate().Model((*serviceRevisionRow)(nil)).Set("state = ?", state).Set("updated_at = ?", now())
	if reason != "" {
		q = q.Set("reason = ?", reason)
	}
	_, err := q.Where("service_id = ? AND number = ?", serviceID, number).Exec(ctx)
	return err
}

// SetRevisionImage records which image the copies of a revision run.
func (s *Store) SetRevisionImage(ctx context.Context, serviceID string, number int, imageID string) error {
	_, err := s.db.NewUpdate().Model((*serviceRevisionRow)(nil)).Set("image_id = ?", imageID).Set("updated_at = ?", now()).
		Where("service_id = ? AND number = ?", serviceID, number).Exec(ctx)
	return err
}
