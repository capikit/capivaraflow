package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"

	"llmflow/internal/domain"
)

func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		for _, m := range []any{(*projectRow)(nil), (*folderRow)(nil)} {
			if _, err := db.NewCreateTable().Model(m).IfNotExists().Exec(ctx); err != nil {
				return fmt.Errorf("create table %T: %w", m, err)
			}
		}
		// Databases created before projects existed lack these columns; new
		// ones already have them from the workflow model.
		for _, col := range []string{"project_id", "folder_id"} {
			if _, err := db.ExecContext(ctx, "SELECT "+col+" FROM workflows WHERE 1 = 0"); err == nil {
				continue
			}
			if _, err := db.NewAddColumn().Model((*workflowRow)(nil)).
				ColumnExpr(col + " VARCHAR(64) NOT NULL DEFAULT ''").Exec(ctx); err != nil {
				return fmt.Errorf("add workflows.%s: %w", col, err)
			}
		}
		indexes := []struct {
			model   any
			name    string
			columns []string
		}{
			{(*projectRow)(nil), "idx_projects_ws", []string{"workspace_id"}},
			{(*folderRow)(nil), "idx_folders_project", []string{"project_id", "parent_id"}},
			{(*workflowRow)(nil), "idx_workflows_project", []string{"project_id", "folder_id"}},
		}
		for _, ix := range indexes {
			q := db.NewCreateIndex().Model(ix.model).Index(ix.name).Column(ix.columns...)
			if db.Dialect().Name().String() != "mysql" {
				q = q.IfNotExists()
			}
			if _, err := q.Exec(ctx); err != nil {
				return fmt.Errorf("create index %s: %w", ix.name, err)
			}
		}
		// Every workspace gets a default project holding its existing workflows.
		var wss []workspaceRow
		if err := db.NewSelect().Model(&wss).Scan(ctx); err != nil {
			return err
		}
		for _, ws := range wss {
			var existing []projectRow
			if err := db.NewSelect().Model(&existing).Where("workspace_id = ?", ws.ID).Order("created_at ASC").Limit(1).Scan(ctx); err != nil {
				return err
			}
			var pid string
			if len(existing) > 0 {
				pid = existing[0].ID
			} else {
				p := domain.Project{WorkspaceID: ws.ID, Name: domain.DefaultProjectName}
				if err := createProject(ctx, db, &p); err != nil {
					return err
				}
				pid = p.ID
			}
			if _, err := db.NewUpdate().Model((*workflowRow)(nil)).Set("project_id = ?", pid).
				Where("workspace_id = ? AND project_id = ''", ws.ID).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		return fmt.Errorf("the projects migration cannot be reverted")
	})
}
