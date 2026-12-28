package store

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type workspaceRow struct {
	bun.BaseModel `bun:"table:workspaces"`
	ID            string    `bun:",pk,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	CreatedAt     time.Time `bun:",notnull"`
}

type memberRow struct {
	bun.BaseModel `bun:"table:workspace_members"`
	WorkspaceID   string    `bun:",pk,type:varchar(64)"`
	UserID        string    `bun:",pk,type:varchar(64)"`
	Role          string    `bun:",notnull,type:varchar(16)"`
	CreatedAt     time.Time `bun:",notnull"`
}

var bootstrapMu sync.Mutex

// Bootstrap creates the first admin user with a default workspace atomically.
func (s *Store) Bootstrap(ctx context.Context, u *domain.User, wsName string) (domain.Workspace, error) {
	// One at a time: two first sign-ups sent together would both find no
	// user on a database whose transactions read side by side.
	bootstrapMu.Lock()
	defer bootstrapMu.Unlock()
	var ws domain.Workspace
	err := s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		n, err := tx.NewSelect().Model((*userRow)(nil)).Count(ctx)
		if err != nil {
			return err
		}
		if n > 0 {
			return domain.ErrConflict
		}
		u.IsAdmin = true
		if err := s.createUser(ctx, tx, u); err != nil {
			return err
		}
		ws, err = s.createWorkspace(ctx, tx, wsName, u.ID)
		return err
	})
	return ws, err
}

// CreateWorkspace creates a workspace owned by ownerID.
func (s *Store) CreateWorkspace(ctx context.Context, name, ownerID string) (domain.Workspace, error) {
	var ws domain.Workspace
	err := s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		var err error
		ws, err = s.createWorkspace(ctx, tx, name, ownerID)
		return err
	})
	return ws, err
}

func (s *Store) createWorkspace(ctx context.Context, db bun.IDB, name, ownerID string) (domain.Workspace, error) {
	ws := domain.Workspace{ID: domain.NewID(), Name: name, CreatedAt: now()}
	if _, err := db.NewInsert().Model(&workspaceRow{ID: ws.ID, Name: ws.Name, CreatedAt: ws.CreatedAt}).Exec(ctx); err != nil {
		return ws, err
	}
	if _, err := db.NewInsert().Model(&memberRow{WorkspaceID: ws.ID, UserID: ownerID, Role: string(domain.RoleOwner), CreatedAt: now()}).Exec(ctx); err != nil {
		return ws, err
	}
	return ws, createProject(ctx, db, &domain.Project{WorkspaceID: ws.ID, Name: domain.DefaultProjectName})
}

// UserWorkspaces lists workspaces a user belongs to with their role.
// EnsureSystemWorkspace creates capivaraflow's own workspace when it is missing.
func (s *Store) EnsureSystemWorkspace(ctx context.Context) error {
	n, err := s.rd.NewSelect().Model((*workspaceRow)(nil)).Where("id = ?", domain.SystemWorkspaceID).Count(ctx)
	if err != nil || n > 0 {
		return err
	}
	_, err = s.db.NewInsert().Model(&workspaceRow{ID: domain.SystemWorkspaceID, Name: "System", CreatedAt: now()}).Exec(ctx)
	return err
}

// WorkspaceNames maps every workspace id to its name.
func (s *Store) WorkspaceNames(ctx context.Context) (map[string]string, error) {
	var rows []workspaceRow
	if err := s.rd.NewSelect().Model(&rows).Scan(ctx); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Name
	}
	return out, nil
}

// SystemWorkspace is capivaraflow's own workspace.
func (s *Store) SystemWorkspace(ctx context.Context) (domain.Workspace, error) {
	var r workspaceRow
	if err := s.rd.NewSelect().Model(&r).Where("id = ?", domain.SystemWorkspaceID).Scan(ctx); err != nil {
		return domain.Workspace{}, notFound(err)
	}
	return domain.Workspace{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt, System: true}, nil
}

func (s *Store) UserWorkspaces(ctx context.Context, userID string) ([]domain.WorkspaceWithRole, error) {
	var rows []struct {
		ID        string    `bun:"id"`
		Name      string    `bun:"name"`
		CreatedAt time.Time `bun:"created_at"`
		Role      string    `bun:"role"`
	}
	err := s.rd.NewSelect().TableExpr("workspaces AS w").
		ColumnExpr("w.id, w.name, w.created_at, m.role").
		Join("JOIN workspace_members AS m ON m.workspace_id = w.id").
		Where("m.user_id = ?", userID).Order("w.created_at ASC").Scan(ctx, &rows)
	if err != nil {
		return nil, err
	}
	out := make([]domain.WorkspaceWithRole, len(rows))
	for i, r := range rows {
		out[i] = domain.WorkspaceWithRole{Workspace: domain.Workspace{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt}, Role: domain.Role(r.Role)}
	}
	return out, nil
}

// MemberRole returns the role of userID in workspaceID.
func (s *Store) MemberRole(ctx context.Context, workspaceID, userID string) (domain.Role, error) {
	if workspaceID == domain.SystemWorkspaceID {
		// The system workspace has no members: instance administrators own it.
		if u, err := s.UserByID(ctx, userID); err != nil || !u.IsAdmin {
			return "", domain.ErrNotFound
		}
		return domain.RoleOwner, nil
	}
	return memberRole(ctx, s.rd, workspaceID, userID)
}

// ListMembers lists members with their users.
func (s *Store) ListMembers(ctx context.Context, workspaceID string) ([]domain.Member, error) {
	var rows []memberRow
	if err := s.rd.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Member, 0, len(rows))
	for _, r := range rows {
		m := domain.Member{WorkspaceID: r.WorkspaceID, UserID: r.UserID, Role: domain.Role(r.Role), CreatedAt: r.CreatedAt}
		if u, err := s.UserByID(ctx, r.UserID); err == nil {
			m.User = &u
		}
		out = append(out, m)
	}
	return out, nil
}

// UpsertMember adds a member or changes their role. The owner is not touched
// (domain.ErrOwner): a workspace always has one.
func (s *Store) UpsertMember(ctx context.Context, workspaceID, userID string, role domain.Role) error {
	return s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		cur, err := memberRole(ctx, tx, workspaceID, userID)
		switch {
		case errors.Is(err, domain.ErrNotFound):
			_, err = tx.NewInsert().Model(&memberRow{WorkspaceID: workspaceID, UserID: userID, Role: string(role), CreatedAt: now()}).Exec(ctx)
			return err
		case err != nil:
			return err
		case cur == domain.RoleOwner:
			return domain.ErrOwner
		}
		_, err = tx.NewUpdate().Model((*memberRow)(nil)).Set("role = ?", string(role)).
			Where("workspace_id = ? AND user_id = ? AND role <> ?", workspaceID, userID, string(domain.RoleOwner)).Exec(ctx)
		return err
	})
}

// RemoveMember removes a member, never the owner (domain.ErrOwner).
func (s *Store) RemoveMember(ctx context.Context, workspaceID, userID string) error {
	return s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		if cur, err := memberRole(ctx, tx, workspaceID, userID); err != nil {
			return err
		} else if cur == domain.RoleOwner {
			return domain.ErrOwner
		}
		return deleteOne(ctx, tx.NewDelete().Model((*memberRow)(nil)).
			Where("workspace_id = ? AND user_id = ? AND role <> ?", workspaceID, userID, string(domain.RoleOwner)))
	})
}

func memberRole(ctx context.Context, db bun.IDB, workspaceID, userID string) (domain.Role, error) {
	var r memberRow
	err := db.NewSelect().Model(&r).Where("workspace_id = ? AND user_id = ?", workspaceID, userID).Scan(ctx)
	return domain.Role(r.Role), notFound(err)
}

// AllWorkspaces lists every workspace, oldest first (server-side jobs such
// as the manifests folder; never shown to a user as is).
func (s *Store) AllWorkspaces(ctx context.Context) ([]domain.Workspace, error) {
	var rows []workspaceRow
	if err := s.rd.NewSelect().Model(&rows).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Workspace, len(rows))
	for i, r := range rows {
		out[i] = domain.Workspace{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt}
	}
	return out, nil
}
