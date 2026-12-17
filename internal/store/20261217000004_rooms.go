package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// Agent rooms: discussions of people and AI agents at the workspace level.
// Additive only: four new tables, and one nullable column on conversations
// (the room a task's assistant conversation belongs to), which existing
// conversations leave empty, so a workflow's own conversation stays the
// one its editor shows. A database made by a newer first migration already
// has the column, so it is added only when missing.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		has, err := hasColumn(ctx, db, "conversations", "room_id")
		if err != nil {
			return err
		}
		if !has {
			if _, err := db.NewAddColumn().Table("conversations").ColumnExpr("? VARCHAR(64)", bun.Ident("room_id")).Exec(ctx); err != nil {
				return fmt.Errorf("add conversations.room_id: %w", err)
			}
		}
		for _, m := range []any{(*roomRow)(nil), (*roomParticipantRow)(nil), (*roomMessageRow)(nil), (*roomTaskRow)(nil)} {
			if _, err := db.NewCreateTable().Model(m).IfNotExists().Exec(ctx); err != nil {
				return fmt.Errorf("create room tables: %w", err)
			}
		}
		dialect := db.Dialect().Name().String()
		for _, ix := range []struct {
			model   any
			name    string
			columns []string
		}{
			{(*roomRow)(nil), "idx_rooms_ws", []string{"workspace_id"}},
			{(*roomParticipantRow)(nil), "idx_room_participants_room", []string{"room_id"}},
			{(*roomMessageRow)(nil), "idx_room_messages_room", []string{"room_id", "seq"}},
			{(*roomTaskRow)(nil), "idx_room_tasks_room", []string{"room_id"}},
		} {
			q := db.NewCreateIndex().Model(ix.model).Index(ix.name).Column(ix.columns...)
			if dialect != "mysql" {
				q = q.IfNotExists()
			}
			if _, err := q.Exec(ctx); err != nil {
				return fmt.Errorf("create index %s: %w", ix.name, err)
			}
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		for _, m := range []any{(*roomTaskRow)(nil), (*roomMessageRow)(nil), (*roomParticipantRow)(nil), (*roomRow)(nil)} {
			if _, err := db.NewDropTable().Model(m).IfExists().Exec(ctx); err != nil {
				return err
			}
		}
		_, err := db.NewDropColumn().Table("conversations").Column("room_id").Exec(ctx)
		return err
	})
}
