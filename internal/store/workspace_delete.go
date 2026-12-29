package store

import (
	"context"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// WorkspaceContents counts what a workspace has in the database. The tables
// people keep data in, the rooms that are answering and the manifests folder
// are the caller's to add.
func (s *Store) WorkspaceContents(ctx context.Context, id string) (domain.WorkspaceContents, error) {
	return workspaceContents(ctx, s.rd, id)
}

func workspaceContents(ctx context.Context, db bun.IDB, id string) (domain.WorkspaceContents, error) {
	c := domain.WorkspaceContents{Infra: map[string]int{}}
	unended := []string{string(domain.StatusQueued), string(domain.StatusRunning), string(domain.StatusWaiting)}
	for _, q := range []struct {
		to    *int
		model any
		where string
		args  []any
	}{
		{&c.Projects, (*projectRow)(nil), "", nil},
		{&c.Workflows, (*workflowRow)(nil), "", nil},
		{&c.Active, (*workflowRow)(nil), "active = ?", []any{true}},
		{&c.Apps, (*appRow)(nil), "", nil},
		{&c.Connections, (*credentialRow)(nil), "", nil},
		{&c.Providers, (*providerRow)(nil), "", nil},
		{&c.Rooms, (*roomRow)(nil), "", nil},
		{&c.Pictures, (*mediaRow)(nil), "", nil},
		{&c.Members, (*memberRow)(nil), "", nil},
		{&c.Runs, (*executionRow)(nil), "status IN (?)", []any{bun.In(unended)}},
		{&c.Answers, (*agentTurnRow)(nil), "status = ?", []any{string(domain.TurnRunning)}},
	} {
		sel := db.NewSelect().Model(q.model).Where("workspace_id = ?", id)
		if q.where != "" {
			sel = sel.Where(q.where, q.args...)
		}
		n, err := sel.Count(ctx)
		if err != nil {
			return c, err
		}
		*q.to = int(n)
	}

	// A kind with a table of its own may have a row among the resources too
	// (its labels), and a volume is called something else in its own table:
	// the larger count is the right one.
	var kinds []struct {
		Kind string
		N    int
	}
	if err := db.NewSelect().Model((*infraResourceRow)(nil)).Column("kind").ColumnExpr("COUNT(*) AS n").
		Where("workspace_id = ?", id).Group("kind").Scan(ctx, &kinds); err != nil {
		return c, err
	}
	for _, k := range kinds {
		c.Infra[k.Kind] = k.N
	}
	for kind, model := range map[string]any{"container": (*serviceRow)(nil), "job": (*jobRow)(nil), "volume": (*volumeRow)(nil), "build": (*imageBuildRow)(nil)} {
		n, err := db.NewSelect().Model(model).Where("workspace_id = ?", id).Count(ctx)
		if err != nil {
			return c, err
		}
		if int(n) > c.Infra[kind] {
			c.Infra[kind] = int(n)
		}
	}
	return c, nil
}

// ofWorkspace are the tables whose rows say which workspace they are of, and
// inWorkspace those whose rows belong to a row of one of them (by the column
// that names it). Together they are everything a workspace has in the
// database; TestDeleteWorkspace fails when a new table is missing here.
var (
	ofWorkspace = []any{
		(*agentTurnRow)(nil), (*apiKeyRow)(nil), (*appLinkRow)(nil), (*appRow)(nil), (*appVersionRow)(nil), (*auditRow)(nil), (*conversationRow)(nil),
		(*credentialRefRow)(nil), (*credentialRow)(nil), (*dataKeyRow)(nil), (*executionRow)(nil), (*imageBuildRow)(nil),
		(*infraEventRow)(nil), (*infraResourceRow)(nil), (*jobRow)(nil), (*jobRunRow)(nil), (*mediaRow)(nil), (*memberRow)(nil),
		(*oauthGrantRow)(nil), (*projectRow)(nil), (*providerRow)(nil), (*quotaRow)(nil), (*roomMessageRow)(nil),
		(*roomParticipantRow)(nil), (*roomRow)(nil), (*roomTaskRow)(nil), (*routeAccessRow)(nil), (*serviceRevisionRow)(nil),
		(*serviceRow)(nil), (*volumeRow)(nil), (*workflowRow)(nil),
	}
	inWorkspace = []struct {
		model  any
		column string
		of     any
	}{
		{(*folderRow)(nil), "project_id", (*projectRow)(nil)},
		{(*versionRow)(nil), "workflow_id", (*workflowRow)(nil)},
		{(*triggerStateRow)(nil), "workflow_id", (*workflowRow)(nil)},
		{(*triggerEventRow)(nil), "workflow_id", (*workflowRow)(nil)},
		{(*nodeRunRow)(nil), "execution_id", (*executionRow)(nil)},
		{(*pausedStepRow)(nil), "execution_id", (*executionRow)(nil)},
		{(*messageRow)(nil), "conversation_id", (*conversationRow)(nil)},
	}
)

// DeleteWorkspace deletes a workspace and everything it has in the database.
// It refuses (domain.WorkspaceInUse) while something of it is at work. The
// caller deletes what is kept in files: the users' tables and the pictures.
func (s *Store) DeleteWorkspace(ctx context.Context, id string) error {
	return s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		c, err := workspaceContents(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.InUse() != "" {
			return &domain.WorkspaceInUse{Contents: c}
		}
		if err := deleteWorkspaceRows(ctx, tx, id); err != nil {
			return err
		}
		return deleteOne(ctx, tx.NewDelete().Model((*workspaceRow)(nil)).Where("id = ?", id))
	})
}

// ForgetWorkspace deletes what reached the database for a workspace that no
// longer exists: a schedule that fired while it was being deleted.
func (s *Store) ForgetWorkspace(ctx context.Context, id string) error {
	return s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error { return deleteWorkspaceRows(ctx, tx, id) })
}

func deleteWorkspaceRows(ctx context.Context, tx bun.Tx, id string) error {
	for _, in := range inWorkspace {
		of := tx.NewSelect().Model(in.of).Column("id").Where("workspace_id = ?", id)
		if _, err := tx.NewDelete().Model(in.model).Where("? IN (?)", bun.Ident(in.column), of).Exec(ctx); err != nil {
			return err
		}
	}
	for _, m := range ofWorkspace {
		if _, err := tx.NewDelete().Model(m).Where("workspace_id = ?", id).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}
