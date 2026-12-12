package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		models := []any{
			(*userRow)(nil), (*sessionRow)(nil), (*apiKeyRow)(nil),
			(*workspaceRow)(nil), (*memberRow)(nil),
			(*workflowRow)(nil), (*versionRow)(nil),
			(*executionRow)(nil), (*nodeRunRow)(nil),
			(*credentialRow)(nil), (*providerRow)(nil),
			(*conversationRow)(nil), (*messageRow)(nil),
			(*auditRow)(nil), (*settingRow)(nil),
		}
		for _, m := range models {
			if _, err := db.NewCreateTable().Model(m).IfNotExists().Exec(ctx); err != nil {
				return fmt.Errorf("create table %T: %w", m, err)
			}
		}
		indexes := []struct {
			model   any
			name    string
			columns []string
		}{
			{(*sessionRow)(nil), "idx_sessions_user", []string{"user_id"}},
			{(*memberRow)(nil), "idx_members_user", []string{"user_id"}},
			{(*workflowRow)(nil), "idx_workflows_ws", []string{"workspace_id", "updated_at"}},
			{(*versionRow)(nil), "idx_versions_wf", []string{"workflow_id", "number"}},
			{(*executionRow)(nil), "idx_exec_wf", []string{"workflow_id", "created_at"}},
			{(*executionRow)(nil), "idx_exec_ws", []string{"workspace_id", "created_at"}},
			{(*executionRow)(nil), "idx_exec_status", []string{"status"}},
			{(*nodeRunRow)(nil), "idx_noderuns_exec", []string{"execution_id"}},
			{(*credentialRow)(nil), "idx_creds_ws", []string{"workspace_id"}},
			{(*providerRow)(nil), "idx_providers_ws", []string{"workspace_id"}},
			{(*conversationRow)(nil), "idx_conv_wf", []string{"workflow_id"}},
			{(*messageRow)(nil), "idx_msg_conv", []string{"conversation_id", "created_at"}},
			{(*auditRow)(nil), "idx_audit_ws", []string{"workspace_id", "created_at"}},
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
		return nil
	}, func(ctx context.Context, db *bun.DB) error {
		return fmt.Errorf("the initial migration cannot be reverted")
	})
}
