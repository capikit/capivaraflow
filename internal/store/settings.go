package store

import (
	"context"

	"github.com/uptrace/bun"
)

type settingRow struct {
	bun.BaseModel `bun:"table:settings"`
	Key           string `bun:",pk,type:varchar(128)"`
	Value         string `bun:",notnull,type:text"`
}

// Setting reads an instance setting.
func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var r settingRow
	err := s.db.NewSelect().Model(&r).Where("? = ?", bun.Ident("key"), key).Scan(ctx)
	return r.Value, notFound(err)
}

// SetSetting writes an instance setting.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	return s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*settingRow)(nil)).Where("? = ?", bun.Ident("key"), key).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewInsert().Model(&settingRow{Key: key, Value: value}).Exec(ctx)
		return err
	})
}
