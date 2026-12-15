package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// Infrastructure events: what the system did to applications, jobs and
// routes (see domain.InfraEvent and internal/events).

type infraEventRow struct {
	bun.BaseModel `bun:"table:infra_events"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	ProjectID     string    `bun:",notnull,type:varchar(64),default:''"`
	Kind          string    `bun:",notnull,type:varchar(16)"`
	ObjectID      string    `bun:",notnull,type:varchar(64)"`
	ObjectName    string    `bun:",notnull,type:varchar(255),default:''"`
	Type          string    `bun:",notnull,type:varchar(16)"`
	Reason        string    `bun:",notnull,type:varchar(64)"`
	Message       string    `bun:",notnull,type:text"`
	Count         int       `bun:",notnull,default:1"`
	FirstSeen     time.Time `bun:",notnull"`
	LastSeen      time.Time `bun:",notnull"`
}

func (r *infraEventRow) toDomain() domain.InfraEvent {
	return domain.InfraEvent{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, Kind: r.Kind, ObjectID: r.ObjectID,
		ObjectName: r.ObjectName, Type: r.Type, Reason: r.Reason, Message: r.Message, Count: r.Count,
		FirstSeen: r.FirstSeen, LastSeen: r.LastSeen}
}

// SaveInfraEvents stores a batch of events in one transaction. An event
// identical to one last seen within mergeWithin is merged into it (its
// count added, last seen moved); the others are inserted.
func (s *Store) SaveInfraEvents(ctx context.Context, evs []domain.InfraEvent, mergeWithin time.Duration) error {
	if len(evs) == 0 {
		return nil
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for _, ev := range evs {
			if ev.Count <= 0 {
				ev.Count = 1
			}
			first, last := ev.FirstSeen.UTC().Truncate(time.Microsecond), ev.LastSeen.UTC().Truncate(time.Microsecond)
			if ev.FirstSeen.IsZero() {
				first = now()
			}
			if last.Before(first) {
				last = first
			}
			// The message is text (not indexable on every database), so it
			// is compared here among the object's events with this reason.
			var cands []infraEventRow
			err := tx.NewSelect().Model(&cands).Column("id", "message", "last_seen").
				Where("workspace_id = ? AND kind = ? AND object_id = ? AND type = ? AND reason = ?",
					ev.WorkspaceID, ev.Kind, ev.ObjectID, ev.Type, ev.Reason).
				Where("last_seen >= ?", first.Add(-mergeWithin)).Order("last_seen DESC").Limit(20).Scan(ctx)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			merged := false
			for _, c := range cands {
				if c.Message != ev.Message {
					continue
				}
				if c.LastSeen.After(last) {
					last = c.LastSeen
				}
				if _, err := tx.NewUpdate().Model((*infraEventRow)(nil)).Set("count = count + ?", ev.Count).Set("last_seen = ?", last).
					Set("object_name = ?", ev.ObjectName).Where("id = ?", c.ID).Exec(ctx); err != nil {
					return err
				}
				merged = true
				break
			}
			if merged {
				continue
			}
			row := infraEventRow{ID: domain.NewID(), WorkspaceID: ev.WorkspaceID, ProjectID: ev.ProjectID, Kind: ev.Kind,
				ObjectID: ev.ObjectID, ObjectName: ev.ObjectName, Type: ev.Type, Reason: ev.Reason, Message: ev.Message,
				Count: ev.Count, FirstSeen: first, LastSeen: last}
			if _, err := tx.NewInsert().Model(&row).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

// InfraEvents returns the events matching q, most recently seen first.
func (s *Store) InfraEvents(ctx context.Context, q domain.InfraEventQuery) ([]domain.InfraEvent, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 100
	}
	var rows []infraEventRow
	sel := s.db.NewSelect().Model(&rows).Where("workspace_id = ?", q.WorkspaceID)
	if q.Kind != "" {
		sel = sel.Where("kind = ?", q.Kind)
	}
	if q.ObjectID != "" {
		sel = sel.Where("object_id = ?", q.ObjectID)
	}
	if q.Type != "" {
		sel = sel.Where("type = ?", q.Type)
	}
	if !q.Since.IsZero() {
		sel = sel.Where("last_seen > ?", q.Since.UTC())
	}
	if err := sel.Order("last_seen DESC", "id").Limit(int64(q.Limit)).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.InfraEvent, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

// CapInfraEvents keeps the keep most recently seen events of one object.
func (s *Store) CapInfraEvents(ctx context.Context, workspaceID, kind, objectID string, keep int) error {
	var old []infraEventRow
	err := s.db.NewSelect().Model(&old).Column("id").
		Where("workspace_id = ? AND kind = ? AND object_id = ?", workspaceID, kind, objectID).
		Order("last_seen DESC", "id").Offset(int64(keep)).Limit(1000).Scan(ctx)
	if err != nil || len(old) == 0 {
		return err
	}
	ids := make([]string, len(old))
	for i, r := range old {
		ids[i] = r.ID
	}
	_, err = s.db.NewDelete().Model((*infraEventRow)(nil)).Where("id IN (?)", bun.In(ids)).Exec(ctx)
	return err
}

// ExpireInfraEvents deletes the events last seen before t.
func (s *Store) ExpireInfraEvents(ctx context.Context, t time.Time) (int64, error) {
	res, err := s.db.NewDelete().Model((*infraEventRow)(nil)).Where("last_seen < ?", t.UTC()).Exec(ctx)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
