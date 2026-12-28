package store

import (
	"context"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type userRow struct {
	bun.BaseModel `bun:"table:users"`
	ID            string     `bun:",pk,type:varchar(64)"`
	Email         string     `bun:",notnull,unique,type:varchar(320)"`
	Name          string     `bun:",notnull,type:varchar(200)"`
	PasswordHash  string     `bun:",notnull,type:varchar(255)"`
	IsAdmin       bool       `bun:",notnull,default:false"`
	Locale        string     `bun:",notnull,type:varchar(16),default:'en'"`
	Welcomed      bool       `bun:",notnull,default:false"`
	CreatedAt     time.Time  `bun:",notnull"`
	DisabledAt    *time.Time `bun:",nullzero"`
	LastLoginAt   *time.Time `bun:",nullzero"`
}

func (r *userRow) toDomain() domain.User {
	return domain.User{ID: r.ID, Email: r.Email, Name: r.Name, PasswordHash: r.PasswordHash,
		IsAdmin: r.IsAdmin, Locale: r.Locale, Welcomed: r.Welcomed, CreatedAt: r.CreatedAt,
		DisabledAt: r.DisabledAt, LastLoginAt: r.LastLoginAt}
}

// CountUsers returns how many users exist (0 means setup is pending).
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	n, err := s.rd.NewSelect().Model((*userRow)(nil)).Count(ctx)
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
			return domain.Invalid("email", "another account has this e-mail")
		}
		return err
	}
	return nil
}

// UserByEmail finds a user by e-mail.
func (s *Store) UserByEmail(ctx context.Context, email string) (domain.User, error) {
	var r userRow
	err := s.rd.NewSelect().Model(&r).Where("email = ?", strings.ToLower(strings.TrimSpace(email))).Scan(ctx)
	return r.toDomain(), notFound(err)
}

// UserByID finds a user by id.
func (s *Store) UserByID(ctx context.Context, id string) (domain.User, error) {
	var r userRow
	err := s.rd.NewSelect().Model(&r).Where("id = ?", id).Scan(ctx)
	return r.toDomain(), notFound(err)
}

// ListUsers returns every user.
func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	var rows []userRow
	if err := s.rd.NewSelect().Model(&rows).Order("created_at ASC").Scan(ctx); err != nil {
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
		return domain.Invalid("email", "another account has this e-mail")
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
	n, err := s.rd.NewSelect().Model((*userRow)(nil)).Where("is_admin = ?", true).Where("disabled_at IS NULL").Count(ctx)
	return int(n), err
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
