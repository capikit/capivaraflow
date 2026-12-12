package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		cols := []struct {
			model any
			table string
			name  string
			def   string
		}{
			{(*auditRow)(nil), "audit_log", "project_id", "VARCHAR(64) NOT NULL DEFAULT ''"},
			{(*auditRow)(nil), "audit_log", "workflow_id", "VARCHAR(64) NOT NULL DEFAULT ''"},
			{(*auditRow)(nil), "audit_log", "execution_id", "VARCHAR(64) NOT NULL DEFAULT ''"},
			{(*auditRow)(nil), "audit_log", "target_name", "VARCHAR(200) NOT NULL DEFAULT ''"},
			{(*auditRow)(nil), "audit_log", "ip", "VARCHAR(64) NOT NULL DEFAULT ''"},
			{(*auditRow)(nil), "audit_log", "via", "VARCHAR(16) NOT NULL DEFAULT ''"},
			{(*nodeRunRow)(nil), "node_runs", "logs", "TEXT"},
		}
		for _, c := range cols {
			if _, err := db.ExecContext(ctx, "SELECT "+c.name+" FROM "+c.table+" WHERE 1 = 0"); err == nil {
				continue // created with the column already
			}
			if _, err := db.NewAddColumn().Model(c.model).ColumnExpr(c.name + " " + c.def).Exec(ctx); err != nil {
				return fmt.Errorf("add %s.%s: %w", c.table, c.name, err)
			}
		}
		q := db.NewCreateIndex().Model((*auditRow)(nil)).Index("idx_audit_project").Column("workspace_id", "project_id", "created_at")
		if db.Dialect().Name().String() != "mysql" {
			q = q.IfNotExists()
		}
		if _, err := q.Exec(ctx); err != nil {
			return fmt.Errorf("create index idx_audit_project: %w", err)
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		return fmt.Errorf("the audit detail migration cannot be reverted")
	})
}
