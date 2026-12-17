package store

import (
	"context"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

func (r *userRow) toDomain() domain.User {
	return domain.User{ID: r.ID, Email: r.Email, Name: r.Name, PasswordHash: r.PasswordHash,
		IsAdmin: r.IsAdmin, Locale: r.Locale, Welcomed: r.Welcomed, CreatedAt: r.CreatedAt,
		DisabledAt: r.DisabledAt, LastLoginAt: r.LastLoginAt}
}

// CountUsers returns how many users exist (0 means setup is pending).
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	n, err := s.db.NewSelect().Model((*userRow)(nil)).Count(ctx)
	return int(n), err
}

// CreateUser inserts a user.
func (s *Store) CreateUser(ctx context.Context, u *domain.User) error {
	return s.createUser(ctx, s.db, u)
}

func (s *Store) createUser(ctx context.Context, db bun.IDB, u *domain.User) error {
	if u.ID == "" {
		u.ID = domain.NewID()
	}
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	if u.Locale == "" {
		u.Locale = "en"
	}
	u.CreatedAt = now()
	row := &userRow{ID: u.ID, Email: u.Email, Name: u.Name, PasswordHash: u.PasswordHash,
		IsAdmin: u.IsAdmin, Locale: u.Locale, CreatedAt: u.CreatedAt}
	if _, err := db.NewInsert().Model(row).Exec(ctx); err != nil {
		if isUnique(err) {
			return domain.Invalid("email", "already in use")
		}
		return err
	}
	return nil
}

// UserByEmail finds a user by e-mail.
func (s *Store) UserByEmail(ctx context.Context, email string) (domain.User, error) {
	var r userRow
	err := s.db.NewSelect().Model(&r).Where("email = ?", strings.ToLower(strings.TrimSpace(email))).Scan(ctx)
	return r.toDomain(), notFound(err)
}

// UserByID finds a user by id.
func (s *Store) UserByID(ctx context.Context, id string) (domain.User, error) {
	var r userRow
	err := s.db.NewSelect().Model(&r).Where("id = ?", id).Scan(ctx)
	return r.toDomain(), notFound(err)
}

// ListUsers returns every user.
func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	var rows []userRow
	if err := s.db.NewSelect().Model(&rows).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.User, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

// UpdateUser saves name, locale, admin flag and password hash.
func (s *Store) UpdateUser(ctx context.Context, u domain.User) error {
	_, err := s.db.NewUpdate().Model((*userRow)(nil)).
		Set("name = ?", u.Name).Set("locale = ?", u.Locale).
		Set("is_admin = ?", u.IsAdmin).Set("password_hash = ?", u.PasswordHash).Set("welcomed = ?", u.Welcomed).
		Where("id = ?", u.ID).Exec(ctx)
	return err
}

// UpdateAccount saves what an administrator changes on somebody's account:
// name, e-mail, the administrator flag and whether it is disabled.
func (s *Store) UpdateAccount(ctx context.Context, u domain.User) error {
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	_, err := s.db.NewUpdate().Model((*userRow)(nil)).
		Set("name = ?", u.Name).Set("email = ?", u.Email).Set("is_admin = ?", u.IsAdmin).Set("disabled_at = ?", u.DisabledAt).
		Where("id = ?", u.ID).Exec(ctx)
	if isUnique(err) {
		return domain.Invalid("email", "already in use")
	}
	return err
}

// TouchLogin records that the user signed in now.
func (s *Store) TouchLogin(ctx context.Context, userID string) error {
	_, err := s.db.NewUpdate().Model((*userRow)(nil)).Set("last_login_at = ?", now()).Where("id = ?", userID).Exec(ctx)
	return err
}

// CountActiveAdmins returns how many administrators can still sign in.
func (s *Store) CountActiveAdmins(ctx context.Context) (int, error) {
	n, err := s.db.NewSelect().Model((*userRow)(nil)).Where("is_admin = ?", true).Where("disabled_at IS NULL").Count(ctx)
	return int(n), err
}

// DeleteSessions signs a user out everywhere.
func (s *Store) DeleteSessions(ctx context.Context, userID string) error {
	_, err := s.db.NewDelete().Model((*sessionRow)(nil)).Where("user_id = ?", userID).Exec(ctx)
	return err
}

// SignOutEverywhere ends every session of a user and revokes every API key
// of theirs, in one transaction: whoever stole a session or a key (one
// minted through cli-auth too) is out.
func (s *Store) SignOutEverywhere(ctx context.Context, userID string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*sessionRow)(nil)).Where("user_id = ?", userID).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().Model((*oauthGrantRow)(nil)).Where("user_id = ?", userID).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewDelete().Model((*apiKeyRow)(nil)).Where("user_id = ?", userID).Exec(ctx)
		return err
	})
}

// --- sessions -------------------------------------------------------------

// CreateSession stores a session by token hash.
func (s *Store) CreateSession(ctx context.Context, tokenHash, userID, ua string, expires time.Time) error {
	if len(ua) > 250 {
		ua = ua[:250]
	}
	_, err := s.db.NewInsert().Model(&sessionRow{ID: tokenHash, UserID: userID, UserAgent: ua,
		ExpiresAt: expires.UTC(), CreatedAt: now()}).Exec(ctx)
	return err
}

// SessionUser resolves a valid session to its user.
func (s *Store) SessionUser(ctx context.Context, tokenHash string) (domain.User, error) {
	var sess sessionRow
	if err := s.db.NewSelect().Model(&sess).Where("id = ?", tokenHash).Scan(ctx); err != nil {
		return domain.User{}, notFound(err)
	}
	if time.Now().After(sess.ExpiresAt) {
		_ = s.DeleteSession(ctx, tokenHash)
		return domain.User{}, domain.ErrNotFound
	}
	return s.activeUser(ctx, sess.UserID)
}

// activeUser is UserByID for signing in by a session or a key: a disabled
// account is as if it were not there.
func (s *Store) activeUser(ctx context.Context, id string) (domain.User, error) {
	u, err := s.UserByID(ctx, id)
	if err == nil && u.Disabled() {
		return domain.User{}, domain.ErrNotFound
	}
	return u, err
}

// DeleteSession removes a session.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.NewDelete().Model((*sessionRow)(nil)).Where("id = ?", tokenHash).Exec(ctx)
	return err
}

// DeleteOtherSessions signs a user out everywhere except the session with
// keepHash: after a password change, a stolen session stops working.
func (s *Store) DeleteOtherSessions(ctx context.Context, userID, keepHash string) error {
	_, err := s.db.NewDelete().Model((*sessionRow)(nil)).Where("user_id = ? AND id <> ?", userID, keepHash).Exec(ctx)
	return err
}

// PurgeExpiredSessions deletes expired sessions.
func (s *Store) PurgeExpiredSessions(ctx context.Context) error {
	_, err := s.db.NewDelete().Model((*sessionRow)(nil)).Where("expires_at < ?", now()).Exec(ctx)
	return err
}

// --- API keys -------------------------------------------------------------

// APIKey is the public view of an API key.
type APIKey struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Prefix is the start of the token, to recognise it; the rest is never stored.
	Prefix string `json:"prefix"`
	// Scopes lists where the key works: "api" (REST, capi), "mcp".
	Scopes     []string   `json:"scopes"`
	ReadOnly   bool       `json:"readOnly"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	CreatedAt  time.Time  `json:"createdAt"`
	// WorkspaceID, when set, is the only workspace the key reaches.
	WorkspaceID string `json:"workspaceId,omitempty"`
	// ExpiresAt is when the current secret stops working; keys of MCP
	// sign-in get a new secret through their refresh token.
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// SignIn marks a key minted by MCP sign-in (OAuth); deleting it ends
	// that agent's access, refresh included.
	SignIn bool `json:"signIn,omitempty"`
}

// Allows reports whether the key may be used for scope.
func (k APIKey) Allows(scope string) bool {
	for _, s := range k.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

func apiKeyOf(r apiKeyRow) APIKey {
	k := APIKey{ID: r.ID, Name: r.Name, Prefix: r.Prefix, ReadOnly: r.ReadOnly, LastUsedAt: r.LastUsedAt, CreatedAt: r.CreatedAt, Scopes: []string{},
		WorkspaceID: r.WorkspaceID, ExpiresAt: r.ExpiresAt}
	for _, s := range strings.Split(r.Scopes, ",") {
		if s = strings.TrimSpace(s); s != "" {
			k.Scopes = append(k.Scopes, s)
		}
	}
	return k
}

// CreateAPIKey stores a hashed API key.
func (s *Store) CreateAPIKey(ctx context.Context, userID, name, prefix, hash string, scopes []string, readOnly bool) (APIKey, error) {
	r := &apiKeyRow{ID: domain.NewID(), UserID: userID, Name: name, Prefix: prefix, KeyHash: hash,
		Scopes: strings.Join(scopes, ","), ReadOnly: readOnly, CreatedAt: now()}
	_, err := s.db.NewInsert().Model(r).Exec(ctx)
	return apiKeyOf(*r), err
}

// ListAPIKeys lists a user's keys.
func (s *Store) ListAPIKeys(ctx context.Context, userID string) ([]APIKey, error) {
	var rows []apiKeyRow
	if err := s.db.NewSelect().Model(&rows).Where("user_id = ?", userID).Order("created_at DESC").Scan(ctx); err != nil {
		return nil, err
	}
	var signIn []string
	if err := s.db.NewSelect().Model((*oauthGrantRow)(nil)).Column("key_id").Where("user_id = ?", userID).Scan(ctx, &signIn); err != nil {
		return nil, err
	}
	granted := map[string]bool{}
	for _, id := range signIn {
		granted[id] = true
	}
	out := make([]APIKey, len(rows))
	for i, r := range rows {
		out[i] = apiKeyOf(r)
		out[i].SignIn = granted[r.ID]
	}
	return out, nil
}

// APIKeyOf loads one of userID's keys.
func (s *Store) APIKeyOf(ctx context.Context, userID, id string) (APIKey, error) {
	var r apiKeyRow
	if err := s.db.NewSelect().Model(&r).Where("id = ? AND user_id = ?", id, userID).Scan(ctx); err != nil {
		return APIKey{}, notFound(err)
	}
	k := apiKeyOf(r)
	n, err := s.db.NewSelect().Model((*oauthGrantRow)(nil)).Where("key_id = ?", id).Count(ctx)
	k.SignIn = n > 0
	return k, err
}

// DeleteAPIKey revokes a key owned by userID, and the MCP sign-in grant
// that renews it, if any: its refresh token stops working too.
func (s *Store) DeleteAPIKey(ctx context.Context, userID, id string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewDelete().Model((*apiKeyRow)(nil)).Where("id = ? AND user_id = ?", id, userID).Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		_, err = tx.NewDelete().Model((*oauthGrantRow)(nil)).Where("key_id = ?", id).Exec(ctx)
		return err
	})
}

// APIKeyUser resolves a key hash to its user and the key, and touches
// last_used_at.
func (s *Store) APIKeyUser(ctx context.Context, hash string) (domain.User, APIKey, error) {
	var r apiKeyRow
	if err := s.db.NewSelect().Model(&r).Where("key_hash = ?", hash).Scan(ctx); err != nil {
		return domain.User{}, APIKey{}, notFound(err)
	}
	t := now()
	if r.ExpiresAt != nil && !t.Before(*r.ExpiresAt) {
		return domain.User{}, APIKey{}, domain.ErrNotFound
	}
	_, _ = s.db.NewUpdate().Model((*apiKeyRow)(nil)).Set("last_used_at = ?", t).Where("id = ?", r.ID).Exec(ctx)
	u, err := s.activeUser(ctx, r.UserID)
	return u, apiKeyOf(r), err
}

// --- workspaces -----------------------------------------------------------

// Bootstrap creates the first admin user with a default workspace atomically.
func (s *Store) Bootstrap(ctx context.Context, u *domain.User, wsName string) (domain.Workspace, error) {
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
	n, err := s.db.NewSelect().Model((*workspaceRow)(nil)).Where("id = ?", domain.SystemWorkspaceID).Count(ctx)
	if err != nil || n > 0 {
		return err
	}
	_, err = s.db.NewInsert().Model(&workspaceRow{ID: domain.SystemWorkspaceID, Name: "System", CreatedAt: now()}).Exec(ctx)
	return err
}

// WorkspaceNames maps every workspace id to its name.
func (s *Store) WorkspaceNames(ctx context.Context) (map[string]string, error) {
	var rows []workspaceRow
	if err := s.db.NewSelect().Model(&rows).Scan(ctx); err != nil {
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
	if err := s.db.NewSelect().Model(&r).Where("id = ?", domain.SystemWorkspaceID).Scan(ctx); err != nil {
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
	err := s.db.NewSelect().TableExpr("workspaces AS w").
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
	var r memberRow
	err := s.db.NewSelect().Model(&r).Where("workspace_id = ? AND user_id = ?", workspaceID, userID).Scan(ctx)
	return domain.Role(r.Role), notFound(err)
}

// ListMembers lists members with their users.
func (s *Store) ListMembers(ctx context.Context, workspaceID string) ([]domain.Member, error) {
	var rows []memberRow
	if err := s.db.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID).Order("created_at ASC").Scan(ctx); err != nil {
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

// UpsertMember adds a member or changes their role.
func (s *Store) UpsertMember(ctx context.Context, workspaceID, userID string, role domain.Role) error {
	res, err := s.db.NewUpdate().Model((*memberRow)(nil)).Set("role = ?", string(role)).
		Where("workspace_id = ? AND user_id = ?", workspaceID, userID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = s.db.NewInsert().Model(&memberRow{WorkspaceID: workspaceID, UserID: userID, Role: string(role), CreatedAt: now()}).Exec(ctx)
	return err
}

// RemoveMember removes a member.
func (s *Store) RemoveMember(ctx context.Context, workspaceID, userID string) error {
	_, err := s.db.NewDelete().Model((*memberRow)(nil)).Where("workspace_id = ? AND user_id = ?", workspaceID, userID).Exec(ctx)
	return err
}

// --- audit & settings -----------------------------------------------------

// Audit records an auditable action. Failures are returned but callers
// Audit records an event. When only the workflow is known, its project is
// looked up so the event shows in the project's activity.
func (s *Store) Audit(ctx context.Context, ev domain.AuditEvent) error {
	if ev.WorkflowID != "" && (ev.ProjectID == "" || ev.Actor == domain.ActorWorkflow) {
		var w workflowRow
		if err := s.db.NewSelect().Model(&w).Column("project_id", "name").Where("id = ?", ev.WorkflowID).Scan(ctx); err == nil {
			if ev.ProjectID == "" {
				ev.ProjectID = w.ProjectID
			}
			if ev.TargetName == "" && (ev.Target == "" || ev.Target == ev.WorkflowID) {
				ev.TargetName = w.Name
			}
			if ev.Actor == domain.ActorWorkflow {
				if ev.Details == nil {
					ev.Details = map[string]any{}
				}
				ev.Details["workflow"] = w.Name
			}
		}
	}
	if ev.Actor == "" {
		ev.Actor = domain.ActorUser
	}
	_, err := s.db.NewInsert().Model(&auditRow{ID: domain.NewID(), WorkspaceID: ev.WorkspaceID, ProjectID: ev.ProjectID,
		WorkflowID: ev.WorkflowID, ExecutionID: ev.ExecutionID, UserID: ev.UserID, Actor: ev.Actor, Action: ev.Action,
		Target: ev.Target, TargetName: truncName(ev.TargetName), IP: ev.IP, Via: ev.Via, Details: ev.Details, CreatedAt: now()}).Exec(ctx)
	return err
}

func truncName(s string) string {
	if len(s) > 200 {
		return s[:200]
	}
	return s
}

// AuditEntry is kept as the list type for older callers.
type AuditEntry = domain.AuditEvent

// ListAudit returns events matching q, newest first, with user names.
func (s *Store) ListAudit(ctx context.Context, q domain.AuditQuery) ([]domain.AuditEvent, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 200
	}
	var rows []auditRow
	sel := s.db.NewSelect().Model(&rows).Where("workspace_id = ?", q.WorkspaceID)
	if q.ProjectID != "" {
		sel = sel.Where("project_id = ?", q.ProjectID)
	}
	if q.WorkflowID != "" {
		sel = sel.Where("workflow_id = ?", q.WorkflowID)
	}
	if q.Actor != "" {
		sel = sel.Where("actor = ?", q.Actor)
	}
	if q.ActionPrefix != "" {
		sel = sel.Where("action LIKE ?", q.ActionPrefix+"%")
	}
	if !q.Before.IsZero() {
		sel = sel.Where("created_at < ?", q.Before)
	}
	if err := sel.Order("created_at DESC").Limit(int64(q.Limit)).Scan(ctx); err != nil {
		return nil, err
	}
	names := map[string]string{}
	out := make([]domain.AuditEvent, len(rows))
	for i, r := range rows {
		if _, ok := names[r.UserID]; !ok && r.UserID != "" {
			var u userRow
			if err := s.db.NewSelect().Model(&u).Column("name").Where("id = ?", r.UserID).Scan(ctx); err == nil {
				names[r.UserID] = u.Name
			}
		}
		out[i] = domain.AuditEvent{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, WorkflowID: r.WorkflowID,
			ExecutionID: r.ExecutionID, UserID: r.UserID, UserName: names[r.UserID], Actor: r.Actor, Action: r.Action,
			Target: r.Target, TargetName: r.TargetName, IP: r.IP, Via: r.Via, Details: r.Details, CreatedAt: r.CreatedAt}
	}
	return out, nil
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

// AllWorkspaces lists every workspace, oldest first (server-side jobs such
// as the manifests folder; never shown to a user as is).
func (s *Store) AllWorkspaces(ctx context.Context) ([]domain.Workspace, error) {
	var rows []workspaceRow
	if err := s.db.NewSelect().Model(&rows).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Workspace, len(rows))
	for i, r := range rows {
		out[i] = domain.Workspace{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt}
	}
	return out, nil
}
