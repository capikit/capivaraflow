package store

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// The schema. Until the first release there is one migration: a change to
// the schema is made here and in the models, not in a migration of its own,
// so a new installation never carries the history of how it got here.
func init() {
	migrations.MustRegister(func(ctx context.Context, db *bun.DB) error {
		models := []any{
			(*userRow)(nil), (*sessionRow)(nil), (*apiKeyRow)(nil), (*inviteRow)(nil),
			(*workspaceRow)(nil), (*memberRow)(nil), (*quotaRow)(nil),
			(*projectRow)(nil), (*folderRow)(nil),
			(*workflowRow)(nil), (*versionRow)(nil), (*triggerStateRow)(nil),
			(*executionRow)(nil), (*nodeRunRow)(nil),
			(*credentialRow)(nil), (*credentialRefRow)(nil), (*providerRow)(nil), (*dataKeyRow)(nil),
			(*conversationRow)(nil), (*messageRow)(nil),
			(*appRow)(nil), (*mediaRow)(nil),
			(*serviceRow)(nil), (*serviceRevisionRow)(nil), (*routeRow)(nil),
			(*jobRow)(nil), (*jobRunRow)(nil), (*volumeRow)(nil),
			(*imageBuildRow)(nil), (*infraEventRow)(nil),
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
			unique  bool
			columns []string
		}{
			{(*sessionRow)(nil), "idx_sessions_user", false, []string{"user_id"}},
			{(*memberRow)(nil), "idx_members_user", false, []string{"user_id"}},
			{(*projectRow)(nil), "idx_projects_ws", false, []string{"workspace_id"}},
			{(*folderRow)(nil), "idx_folders_project", false, []string{"project_id", "parent_id"}},
			{(*workflowRow)(nil), "idx_workflows_ws", false, []string{"workspace_id", "updated_at"}},
			{(*workflowRow)(nil), "idx_workflows_project", false, []string{"project_id", "folder_id"}},
			{(*versionRow)(nil), "idx_versions_wf", false, []string{"workflow_id", "number"}},
			{(*executionRow)(nil), "idx_exec_wf", false, []string{"workflow_id", "created_at"}},
			{(*executionRow)(nil), "idx_exec_ws", false, []string{"workspace_id", "created_at"}},
			{(*executionRow)(nil), "idx_exec_status", false, []string{"status"}},
			{(*nodeRunRow)(nil), "idx_noderuns_exec", false, []string{"execution_id"}},
			{(*credentialRow)(nil), "idx_creds_ws", false, []string{"workspace_id"}},
			{(*credentialRefRow)(nil), "idx_credential_refs_ws_name", false, []string{"workspace_id", "credential"}},
			{(*providerRow)(nil), "idx_providers_ws", false, []string{"workspace_id"}},
			{(*dataKeyRow)(nil), "idx_data_keys_ws", false, []string{"workspace_id", "active"}},
			{(*conversationRow)(nil), "idx_conv_wf", false, []string{"workflow_id"}},
			{(*messageRow)(nil), "idx_msg_conv", false, []string{"conversation_id", "created_at"}},
			// An app's short name is unique inside its workspace only: one
			// workspace must not learn another's app names.
			{(*appRow)(nil), "idx_apps_ws_slug", true, []string{"workspace_id", "slug"}},
			{(*mediaRow)(nil), "idx_media_ws", false, []string{"workspace_id", "created_at"}},
			{(*serviceRow)(nil), "idx_services_ws_name", true, []string{"workspace_id", "name"}},
			{(*serviceRevisionRow)(nil), "idx_service_revisions_number", true, []string{"service_id", "number"}},
			{(*routeRow)(nil), "idx_routes_ws_name", true, []string{"workspace_id", "name"}},
			{(*routeRow)(nil), "idx_routes_host_path", true, []string{"host", "path"}},
			{(*jobRow)(nil), "idx_jobs_ws_name", true, []string{"workspace_id", "name"}},
			{(*jobRunRow)(nil), "idx_job_runs_job", false, []string{"job_id", "started_at"}},
			{(*volumeRow)(nil), "idx_volumes_ws", false, []string{"workspace_id"}},
			// Built images are shared by every workspace under local/<name>.
			{(*imageBuildRow)(nil), "idx_image_builds_name", true, []string{"name"}},
			{(*infraEventRow)(nil), "idx_infra_events_object", false, []string{"workspace_id", "kind", "object_id", "last_seen"}},
			{(*infraEventRow)(nil), "idx_infra_events_workspace", false, []string{"workspace_id", "last_seen"}},
			{(*infraEventRow)(nil), "idx_infra_events_last_seen", false, []string{"last_seen"}},
			{(*auditRow)(nil), "idx_audit_ws", false, []string{"workspace_id", "created_at"}},
			{(*auditRow)(nil), "idx_audit_project", false, []string{"workspace_id", "project_id", "created_at"}},
		}
		for _, ix := range indexes {
			q := db.NewCreateIndex().Model(ix.model).Index(ix.name).Column(ix.columns...)
			if ix.unique {
				q = q.Unique()
			}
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
