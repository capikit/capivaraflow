package store

import (
	"context"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type apiKeyRow struct {
	bun.BaseModel `bun:"table:api_keys"`
	ID            string     `bun:",pk,type:varchar(64)"`
	UserID        string     `bun:",notnull,type:varchar(64)"`
	Name          string     `bun:",notnull,type:varchar(200)"`
	Prefix        string     `bun:",notnull,type:varchar(32)"`
	KeyHash       string     `bun:",notnull,unique,type:varchar(128)"`
	Scopes        string     `bun:",notnull,default:'api',type:varchar(64)"`
	ReadOnly      bool       `bun:",notnull,default:false"`
	LastUsedAt    *time.Time `bun:",nullzero"`
	CreatedAt     time.Time  `bun:",notnull"`
	// The workspace a key is bound to (empty: every workspace of its user)
	// and when its secret stops working (nil: never). Keys minted by MCP sign-in have both.
	WorkspaceID string     `bun:",nullzero,type:varchar(64)"`
	ExpiresAt   *time.Time `bun:",nullzero"`
}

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
