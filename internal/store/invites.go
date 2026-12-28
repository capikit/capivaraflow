package store

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type inviteRow struct {
	bun.BaseModel `bun:"table:invites"`
	ID            string     `bun:",pk,type:varchar(64)"`
	TokenHash     string     `bun:",notnull,unique,type:varchar(128)"`
	Label         string     `bun:",notnull,type:varchar(200)"`
	CreatedBy     string     `bun:",notnull,type:varchar(64)"`
	CreatedAt     time.Time  `bun:",notnull"`
	ExpiresAt     time.Time  `bun:",notnull"`
	UsedAt        *time.Time `bun:",nullzero"`
	UsedBy        string     `bun:",notnull,type:varchar(320)"`
}

func (r inviteRow) toDomain() domain.Invite {
	return domain.Invite{ID: r.ID, Label: r.Label, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, UsedAt: r.UsedAt, UsedBy: r.UsedBy}
}

// CreateInvite stores an invite found by the hash of its token.
func (s *Store) CreateInvite(ctx context.Context, tokenHash, label, createdBy string, expires time.Time) (domain.Invite, error) {
	r := inviteRow{ID: domain.NewID(), TokenHash: tokenHash, Label: label, CreatedBy: createdBy, CreatedAt: now(), ExpiresAt: expires.UTC()}
	_, err := s.db.NewInsert().Model(&r).Exec(ctx)
	return r.toDomain(), err
}

// Invites lists every invite, newest first.
func (s *Store) Invites(ctx context.Context) ([]domain.Invite, error) {
	var rows []inviteRow
	if err := s.rd.NewSelect().Model(&rows).Order("created_at DESC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Invite, len(rows))
	for i, r := range rows {
		out[i] = r.toDomain()
	}
	return out, nil
}

// InviteByToken finds an invite by the hash of its token.
func (s *Store) InviteByToken(ctx context.Context, tokenHash string) (domain.Invite, error) {
	var r inviteRow
	if err := s.rd.NewSelect().Model(&r).Where("token_hash = ?", tokenHash).Scan(ctx); err != nil {
		return domain.Invite{}, notFound(err)
	}
	return r.toDomain(), nil
}

// DeleteInvite removes an invite and returns what it was.
func (s *Store) DeleteInvite(ctx context.Context, id string) (domain.Invite, error) {
	var r inviteRow
	err := s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Model(&r).Where("id = ?", id).Scan(ctx); err != nil {
			return notFound(err)
		}
		_, err := tx.NewDelete().Model((*inviteRow)(nil)).Where("id = ?", id).Exec(ctx)
		return err
	})
	return r.toDomain(), err
}

// AcceptInvite creates the account and its workspace and spends the invite,
// all or nothing: two people with the same link cannot both get in.
func (s *Store) AcceptInvite(ctx context.Context, tokenHash string, u *domain.User, workspace string) error {
	return s.Tx(ctx, func(ctx context.Context, tx bun.Tx) error {
		t := now()
		res, err := tx.NewUpdate().Model((*inviteRow)(nil)).Set("used_at = ?", t).Set("used_by = ?", u.Email).
			Where("token_hash = ? AND used_at IS NULL AND expires_at > ?", tokenHash, t).Exec(ctx)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.ErrNotFound
		}
		_, err = s.createAccount(ctx, tx, u, workspace)
		return err
	})
}
