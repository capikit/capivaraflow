package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/media"
)

// mediaRow is the record of a picture a workspace uploaded (internal/media
// keeps the file).
type mediaRow struct {
	bun.BaseModel `bun:"table:media"`
	ID            string    `bun:",pk,type:varchar(32)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	Type          string    `bun:",notnull,type:varchar(32)"`
	Size          int64     `bun:",notnull,default:0"`
	CreatedBy     string    `bun:",notnull,type:varchar(64),default:''"`
	CreatedAt     time.Time `bun:",notnull"`
}

func (r mediaRow) item() media.Item {
	return media.Item{ID: r.ID, WorkspaceID: r.WorkspaceID, Name: r.Name, Type: r.Type, Size: r.Size, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt}
}

// MediaItems lists a workspace's pictures, newest first.
func (s *Store) MediaItems(ctx context.Context, workspaceID string) ([]media.Item, error) {
	var rows []mediaRow
	if err := s.db.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID).Order("created_at DESC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]media.Item, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.item())
	}
	return out, nil
}

// MediaItem returns one picture's record.
func (s *Store) MediaItem(ctx context.Context, id string) (media.Item, error) {
	var r mediaRow
	if err := s.db.NewSelect().Model(&r).Where("id = ?", id).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return media.Item{}, domain.ErrNotFound
		}
		return media.Item{}, err
	}
	return r.item(), nil
}

// MediaSize is how many bytes a workspace's pictures take.
func (s *Store) MediaSize(ctx context.Context, workspaceID string) (int64, error) {
	var total sql.NullInt64
	err := s.db.NewSelect().Model((*mediaRow)(nil)).ColumnExpr("SUM(size)").Where("workspace_id = ?", workspaceID).Scan(ctx, &total)
	return total.Int64, err
}

// AddMedia records a picture.
func (s *Store) AddMedia(ctx context.Context, it media.Item) error {
	_, err := s.db.NewInsert().Model(&mediaRow{ID: it.ID, WorkspaceID: it.WorkspaceID, Name: it.Name, Type: it.Type, Size: it.Size,
		CreatedBy: it.CreatedBy, CreatedAt: it.CreatedAt}).Exec(ctx)
	return err
}

// DeleteMedia drops a picture's record.
func (s *Store) DeleteMedia(ctx context.Context, workspaceID, id string) error {
	return deleteOne(ctx, s.db.NewDelete().Model((*mediaRow)(nil)).Where("workspace_id = ? AND id = ?", workspaceID, id))
}
