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

// appVersionRow is an app as it was after a change (see
// domain/app_version.go). The spec holds what a version keeps of an app
// (App.Shape).
type appVersionRow struct {
	bun.BaseModel `bun:"table:app_versions"`
	ID            string            `bun:",pk,type:varchar(64)"`
	AppID         string            `bun:",notnull,type:varchar(64)"`
	WorkspaceID   string            `bun:",notnull,type:varchar(64)"`
	Number        int               `bun:",notnull"`
	Spec          domain.App        `bun:",type:json"`
	Size          int               `bun:",notnull"` // of the spec, in bytes
	Changes       domain.AppChanges `bun:",type:json"`
	Source        string            `bun:",notnull,type:varchar(32)"`
	Actor         string            `bun:",notnull,type:varchar(64)"`
	RestoredFrom  int               `bun:",notnull"`
	CreatedAt     time.Time         `bun:",notnull"`
	UpdatedAt     time.Time         `bun:",notnull"`
}

func newAppVersion(a domain.App, was domain.App, number int, info domain.RevisionInfo, t time.Time) appVersionRow {
	r := appVersionRow{ID: domain.NewID(), AppID: a.ID, WorkspaceID: a.WorkspaceID, Number: number, Spec: a.Shape(), Changes: a.ChangedFrom(was),
		Source: info.Source, Actor: info.Actor, RestoredFrom: info.RestoredFrom, CreatedAt: t, UpdatedAt: t}
	text, _ := json.Marshal(r.Spec)
	r.Size = len(text)
	return r
}

// goesOn tells whether a save is one more of the same piece of work: the
// same person, the same way, soon after the last one.
func (r appVersionRow) goesOn(info domain.RevisionInfo, t time.Time) bool {
	return r.Source == info.Source && r.Actor == info.Actor && r.RestoredFrom == 0 && info.RestoredFrom == 0 &&
		t.Sub(r.UpdatedAt) <= domain.AppVersionPause && t.Sub(r.CreatedAt) <= domain.AppVersionSpan
}

// recordAppVersion keeps what a save made of an app, in the transaction that
// saves it. was is what the app was before (nil for a new one); who saves
// and from where comes with ctx (domain.WithRevisionInfo).
func recordAppVersion(ctx context.Context, tx bun.IDB, was *domain.App, is domain.App, t time.Time) error {
	info, _ := domain.RevisionInfoFrom(ctx)
	if info.Source == "" {
		info.Source = domain.RevisionAPI
	}
	var last []appVersionRow // the newest two, the newest first
	if err := tx.NewSelect().Model(&last).Where("app_id = ?", is.ID).Order("number DESC").Limit(2).Scan(ctx); err != nil {
		return err
	}
	if len(last) == 0 && was != nil {
		// Saved before versions were kept: the first is what it was.
		first := newAppVersion(*was, domain.App{}, 1, domain.RevisionInfo{}, was.UpdatedAt)
		if _, err := tx.NewInsert().Model(&first).Exec(ctx); err != nil {
			return err
		}
		last = append(last, first)
	}
	if len(last) == 0 {
		row := newAppVersion(is, domain.App{}, 1, info, t)
		_, err := tx.NewInsert().Model(&row).Exec(ctx)
		return err
	}
	if last[0].Spec.SameShape(is) {
		return nil
	}
	if !last[0].goesOn(info, t) {
		row := newAppVersion(is, last[0].Spec, last[0].Number+1, info, t)
		if _, err := tx.NewInsert().Model(&row).Exec(ctx); err != nil {
			return err
		}
		return trimAppVersions(ctx, tx, is.ID)
	}
	// One more save of the same work: the version is what the app is now, and
	// the one before it stays.
	var before domain.App
	if len(last) == 2 {
		if before = last[1].Spec; before.SameShape(is) { // all of it was undone
			_, err := tx.NewDelete().Model(&last[0]).WherePK().Exec(ctx)
			return err
		}
	}
	row := newAppVersion(is, before, last[0].Number, info, t)
	row.ID, row.CreatedAt = last[0].ID, last[0].CreatedAt
	if _, err := tx.NewUpdate().Model(&row).WherePK().Exec(ctx); err != nil {
		return err
	}
	return trimAppVersions(ctx, tx, is.ID)
}

// trimAppVersions drops the oldest versions of an app that has more than it
// keeps.
func trimAppVersions(ctx context.Context, tx bun.IDB, app string) error {
	var kept []appVersionRow
	if err := tx.NewSelect().Model(&kept).Column("number", "size").Where("app_id = ?", app).Order("number DESC").Scan(ctx); err != nil {
		return err
	}
	room := 0
	for i, v := range kept {
		if room += v.Size; i >= domain.AppVersionsKept || (i >= 2 && room > domain.AppVersionsBytes) {
			_, err := tx.NewDelete().Model((*appVersionRow)(nil)).Where("app_id = ? AND number <= ?", app, v.Number).Exec(ctx)
			return err
		}
	}
	return nil
}

func (s *Store) appVersion(ctx context.Context, r appVersionRow, names map[string]string) domain.AppVersion {
	if _, ok := names[r.Actor]; !ok && r.Actor != "" {
		if u, err := s.UserByID(ctx, r.Actor); err == nil {
			names[r.Actor] = u.Name
		}
	}
	return domain.AppVersion{Number: r.Number, Source: r.Source, Actor: r.Actor, ActorName: names[r.Actor], RestoredFrom: r.RestoredFrom,
		Changes: r.Changes, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// AppVersions lists the versions kept of an app, newest first, without the
// app each one was.
func (s *Store) AppVersions(ctx context.Context, app string) ([]domain.AppVersion, error) {
	var rows []appVersionRow
	if err := s.rd.NewSelect().Model(&rows).ExcludeColumn("spec").Where("app_id = ?", app).Order("number DESC").Scan(ctx); err != nil {
		return nil, err
	}
	names := map[string]string{}
	out := make([]domain.AppVersion, len(rows))
	for i, r := range rows {
		out[i] = s.appVersion(ctx, r, names)
		out[i].Current = i == 0
	}
	return out, nil
}

// AppVersion loads a version of an app: what the app would be after going
// back to it.
func (s *Store) AppVersion(ctx context.Context, a domain.App, number int) (domain.AppVersion, error) {
	var r appVersionRow
	err := s.rd.NewSelect().Model(&r).Where("app_id = ? AND number = ?", a.ID, number).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.AppVersion{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.AppVersion{}, err
	}
	v := s.appVersion(ctx, r, map[string]string{})
	app := a.As(r.Spec)
	v.App, v.Current = &app, r.Spec.SameShape(a)
	return v, nil
}
