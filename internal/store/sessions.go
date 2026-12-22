package store

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type sessionRow struct {
	bun.BaseModel `bun:"table:sessions"`
	ID            string    `bun:",pk,type:varchar(128)"` // sha256 of the token
	UserID        string    `bun:",notnull,type:varchar(64)"`
	UserAgent     string    `bun:",type:varchar(255)"`
	ExpiresAt     time.Time `bun:",notnull"`
	CreatedAt     time.Time `bun:",notnull"`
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
	if err := s.rd.NewSelect().Model(&sess).Where("id = ?", tokenHash).Scan(ctx); err != nil {
		return domain.User{}, notFound(err)
	}
	if time.Now().After(sess.ExpiresAt) {
		_ = s.DeleteSession(ctx, tokenHash)
		return domain.User{}, domain.ErrNotFound
	}
	return s.activeUser(ctx, sess.UserID)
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
