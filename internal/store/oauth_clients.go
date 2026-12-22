package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// MCP sign-in (OAuth 2.1 for agent harnesses, see docs/mcp.md): the clients
// that registered themselves, and the grants a person allowed. A grant's
// access token is an ordinary API key (api_keys, scope mcp, bound to one
// workspace, with an expiry); the grant keeps the hash of its refresh token.

type oauthClientRow struct {
	bun.BaseModel `bun:"table:oauth_clients"`
	ID            string     `bun:",pk,type:varchar(64)"`
	Name          string     `bun:",notnull,type:varchar(200)"`
	RedirectURIs  string     `bun:",notnull,type:text"` // JSON array
	CreatedAt     time.Time  `bun:",notnull"`
	LastUsedAt    *time.Time `bun:",nullzero"`
}

type oauthGrantRow struct {
	bun.BaseModel `bun:"table:oauth_grants"`
	ID            string    `bun:",pk,type:varchar(64)"`
	ClientID      string    `bun:",notnull,type:varchar(64)"`
	UserID        string    `bun:",notnull,type:varchar(64)"`
	KeyID         string    `bun:",notnull,unique,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	RefreshHash   string    `bun:",notnull,type:varchar(128)"`
	ReadOnly      bool      `bun:",notnull,default:false"`
	CreatedAt     time.Time `bun:",notnull"`
	RefreshedAt   time.Time `bun:",notnull"`
	ExpiresAt     time.Time `bun:",notnull"` // when the refresh token stops working
}

// OAuthClient is an agent harness that registered itself (RFC 7591). Its
// name is what it says about itself, never checked.
type OAuthClient struct {
	ID           string
	Name         string
	RedirectURIs []string
	CreatedAt    time.Time
}

// OAuthGrant is what a person allowed one client: the key it renews.
type OAuthGrant struct {
	ID, ClientID, UserID, KeyID, WorkspaceID, RefreshHash string
	ReadOnly                                              bool
	ExpiresAt                                             time.Time
}

func (r oauthGrantRow) toGrant() OAuthGrant {
	return OAuthGrant{ID: r.ID, ClientID: r.ClientID, UserID: r.UserID, KeyID: r.KeyID, WorkspaceID: r.WorkspaceID,
		RefreshHash: r.RefreshHash, ReadOnly: r.ReadOnly, ExpiresAt: r.ExpiresAt}
}

// CreateOAuthClient stores a registered client.
func (s *Store) CreateOAuthClient(ctx context.Context, name string, redirects []string) (OAuthClient, error) {
	uris, err := json.Marshal(redirects)
	if err != nil {
		return OAuthClient{}, err
	}
	r := oauthClientRow{ID: domain.NewID(), Name: name, RedirectURIs: string(uris), CreatedAt: now()}
	if _, err := s.db.NewInsert().Model(&r).Exec(ctx); err != nil {
		return OAuthClient{}, err
	}
	return OAuthClient{ID: r.ID, Name: r.Name, RedirectURIs: redirects, CreatedAt: r.CreatedAt}, nil
}

// OAuthClient loads a registered client.
func (s *Store) OAuthClient(ctx context.Context, id string) (OAuthClient, error) {
	var r oauthClientRow
	if err := s.rd.NewSelect().Model(&r).Where("id = ?", id).Scan(ctx); err != nil {
		return OAuthClient{}, notFound(err)
	}
	c := OAuthClient{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt}
	if err := json.Unmarshal([]byte(r.RedirectURIs), &c.RedirectURIs); err != nil {
		return OAuthClient{}, err
	}
	return c, nil
}

// TouchOAuthClient notes that a client was used, so it does not expire.
func (s *Store) TouchOAuthClient(ctx context.Context, id string) error {
	_, err := s.db.NewUpdate().Model((*oauthClientRow)(nil)).Set("last_used_at = ?", now()).Where("id = ?", id).Exec(ctx)
	return err
}

// CountOAuthClients counts the registered clients.
func (s *Store) CountOAuthClients(ctx context.Context) (int, error) {
	n, err := s.rd.NewSelect().Model((*oauthClientRow)(nil)).Count(ctx)
	return int(n), err
}

// PurgeOAuth forgets what is no longer of use: grants whose refresh token
// expired (with their keys), grants whose key was revoked, clients that never
// got a grant within neverUsed of registering, and clients without a grant
// unused for idle.
func (s *Store) PurgeOAuth(ctx context.Context, neverUsed, idle time.Duration) error {
	t := now()
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var expired []oauthGrantRow
		if err := tx.NewSelect().Model(&expired).Where("expires_at < ?", t).Scan(ctx); err != nil {
			return err
		}
		for _, g := range expired {
			if _, err := tx.NewDelete().Model((*apiKeyRow)(nil)).Where("id = ?", g.KeyID).Exec(ctx); err != nil {
				return err
			}
			if _, err := tx.NewDelete().Model((*oauthGrantRow)(nil)).Where("id = ?", g.ID).Exec(ctx); err != nil {
				return err
			}
		}
		if _, err := tx.NewDelete().Model((*oauthGrantRow)(nil)).
			Where("key_id NOT IN (?)", tx.NewSelect().Model((*apiKeyRow)(nil)).Column("id")).Exec(ctx); err != nil {
			return err
		}
		withGrant := tx.NewSelect().Model((*oauthGrantRow)(nil)).Column("client_id")
		_, err := tx.NewDelete().Model((*oauthClientRow)(nil)).
			Where("id NOT IN (?)", withGrant).
			WhereGroup(" AND ", func(q *bun.DeleteQuery) *bun.DeleteQuery {
				return q.Where("last_used_at IS NULL AND created_at < ?", t.Add(-neverUsed)).
					WhereOr("last_used_at < ?", t.Add(-idle))
			}).Exec(ctx)
		return err
	})
}

// CreateOAuthGrant stores a key minted by MCP sign-in and the grant that
// renews it, in one transaction.
func (s *Store) CreateOAuthGrant(ctx context.Context, key NewKey, g OAuthGrant) (APIKey, error) {
	t := now()
	k := &apiKeyRow{ID: domain.NewID(), UserID: g.UserID, Name: key.Name, Prefix: key.Prefix, KeyHash: key.Hash,
		Scopes: "mcp", ReadOnly: g.ReadOnly, CreatedAt: t, WorkspaceID: g.WorkspaceID, ExpiresAt: &key.ExpiresAt}
	gr := &oauthGrantRow{ID: g.ID, ClientID: g.ClientID, UserID: g.UserID, KeyID: k.ID, WorkspaceID: g.WorkspaceID,
		RefreshHash: g.RefreshHash, ReadOnly: g.ReadOnly, CreatedAt: t, RefreshedAt: t, ExpiresAt: g.ExpiresAt.UTC()}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(k).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewInsert().Model(gr).Exec(ctx)
		return err
	})
	out := apiKeyOf(*k)
	out.SignIn = true
	return out, err
}

// NewKey is the secret part of a key about to be stored: only its hash.
type NewKey struct {
	Name, Prefix, Hash string
	ExpiresAt          time.Time
}

// OAuthGrant loads a grant by id.
func (s *Store) OAuthGrant(ctx context.Context, id string) (OAuthGrant, error) {
	var r oauthGrantRow
	if err := s.rd.NewSelect().Model(&r).Where("id = ?", id).Scan(ctx); err != nil {
		return OAuthGrant{}, notFound(err)
	}
	return r.toGrant(), nil
}

// ErrStaleRefresh is returned when a refresh token was already used.
var ErrStaleRefresh = errors.New("refresh token already used")

// RotateOAuthGrant gives a grant's key a new secret and the grant a new
// refresh token, but only while oldRefresh is still the current one: of two
// uses of the same refresh token, one wins and the other gets
// ErrStaleRefresh. A grant whose key was revoked gets domain.ErrNotFound.
func (s *Store) RotateOAuthGrant(ctx context.Context, id, oldRefresh, newRefresh string, key NewKey, refreshExpires time.Time) (APIKey, error) {
	var out APIKey
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var g oauthGrantRow
		if err := tx.NewSelect().Model(&g).Where("id = ?", id).Scan(ctx); err != nil {
			return notFound(err)
		}
		t := now()
		res, err := tx.NewUpdate().Model((*oauthGrantRow)(nil)).
			Set("refresh_hash = ?", newRefresh).Set("refreshed_at = ?", t).Set("expires_at = ?", refreshExpires.UTC()).
			Where("id = ? AND refresh_hash = ?", id, oldRefresh).Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrStaleRefresh
		}
		exp := key.ExpiresAt.UTC()
		res, err = tx.NewUpdate().Model((*apiKeyRow)(nil)).
			Set("key_hash = ?", key.Hash).Set("prefix = ?", key.Prefix).Set("expires_at = ?", exp).
			Where("id = ? AND user_id = ?", g.KeyID, g.UserID).Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return domain.ErrNotFound
		}
		var k apiKeyRow
		if err := tx.NewSelect().Model(&k).Where("id = ?", g.KeyID).Scan(ctx); err != nil {
			return err
		}
		out = apiKeyOf(k)
		out.SignIn = true
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return out, err
}

// RevokeOAuthGrant deletes a grant and its key: the agent's access token
// and refresh token both stop working.
func (s *Store) RevokeOAuthGrant(ctx context.Context, id string) (OAuthGrant, error) {
	var g oauthGrantRow
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(&g).Where("id = ?", id).Scan(ctx); err != nil {
			return notFound(err)
		}
		if _, err := tx.NewDelete().Model((*apiKeyRow)(nil)).Where("id = ?", g.KeyID).Exec(ctx); err != nil {
			return err
		}
		_, err := tx.NewDelete().Model((*oauthGrantRow)(nil)).Where("id = ?", id).Exec(ctx)
		return err
	})
	return g.toGrant(), err
}
