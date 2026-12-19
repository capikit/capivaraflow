package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type routeRow struct {
	bun.BaseModel `bun:"table:routes"`
	ID            string       `bun:",pk,type:varchar(64)"`
	WorkspaceID   string       `bun:",notnull,type:varchar(64)"`
	ProjectID     string       `bun:",notnull,type:varchar(64),default:''"`
	Name          string       `bun:",notnull,type:varchar(64)"`
	Host          string       `bun:",notnull,type:varchar(255),default:''"`
	Path          string       `bun:",notnull,type:varchar(255)"`
	Spec          domain.Route `bun:",type:json"`
	CreatedAt     time.Time    `bun:",notnull"`
	UpdatedAt     time.Time    `bun:",notnull"`
}

func (r *routeRow) toDomain() domain.Route {
	o := r.Spec
	o.ID, o.WorkspaceID, o.ProjectID, o.Name, o.Host, o.Path = r.ID, r.WorkspaceID, r.ProjectID, r.Name, r.Host, r.Path
	o.CreatedAt, o.UpdatedAt = r.CreatedAt, r.UpdatedAt
	if o.TCP() {
		o.Path = ""
	}
	return o
}

// SaveRoute creates or replaces a route (by workspace and name). Host and
// path are unique across the server, since every workspace shares it.
func (s *Store) SaveRoute(ctx context.Context, rt domain.Route) (domain.Route, error) {
	if err := rt.Normalize(); err != nil {
		return domain.Route{}, err
	}
	var out domain.Route
	path := rt.Path
	if rt.TCP() {
		path = domain.TCPPath(rt.ListenPort)
	}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var taken routeRow
		err := tx.NewSelect().Model(&taken).Where("host = ? AND path = ?", rt.Host, path).Limit(1).Scan(ctx)
		if err == nil && !(taken.WorkspaceID == rt.WorkspaceID && taken.Name == rt.Name) {
			if rt.TCP() {
				return domain.Invalid("listenPort", fmt.Sprintf("another route already takes port %d of the server", rt.ListenPort))
			}
			return domain.Invalid("path", fmt.Sprintf("another route already answers %s%s", rt.Host, rt.Path))
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var cur routeRow
		err = tx.NewSelect().Model(&cur).Where("workspace_id = ? AND name = ?", rt.WorkspaceID, rt.Name).Scan(ctx)
		t := now()
		isNew := errors.Is(err, sql.ErrNoRows)
		switch {
		case isNew:
			rt.ID, rt.CreatedAt = domain.NewID(), t
		case err != nil:
			return err
		default:
			rt.ID, rt.CreatedAt, rt.CreatedBy = cur.ID, cur.CreatedAt, cur.Spec.CreatedBy
			if rt.ProjectID == "" {
				rt.ProjectID = cur.ProjectID
			}
		}
		rt.UpdatedAt = t
		row := routeRow{ID: rt.ID, WorkspaceID: rt.WorkspaceID, ProjectID: rt.ProjectID, Name: rt.Name, Host: rt.Host, Path: path,
			Spec: rt, CreatedAt: rt.CreatedAt, UpdatedAt: t}
		if isNew {
			_, err = tx.NewInsert().Model(&row).Exec(ctx)
		} else {
			_, err = tx.NewUpdate().Model(&row).WherePK().Exec(ctx)
		}
		out = row.toDomain()
		return err
	})
	return out, err
}

// Routes lists routes of one workspace, or of all when empty.
func (s *Store) Routes(ctx context.Context, workspaceID string) ([]domain.Route, error) {
	var rows []routeRow
	q := s.db.NewSelect().Model(&rows).Order("name ASC")
	if workspaceID != "" {
		q = q.Where("workspace_id = ?", workspaceID)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Route, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, s.fillAppIDs(ctx, out)
}

// fillAppIDs sets AppID on the routes that point to an app.
func (s *Store) fillAppIDs(ctx context.Context, routes []domain.Route) error {
	var apps []appRow
	for i := range routes {
		if routes[i].App == "" {
			continue
		}
		if apps == nil {
			if err := s.db.NewSelect().Model(&apps).Column("id", "workspace_id", "slug").Scan(ctx); err != nil {
				return err
			}
			apps = append(apps, appRow{})
		}
		for _, a := range apps {
			if a.WorkspaceID == routes[i].WorkspaceID && a.Slug == routes[i].App {
				routes[i].AppID = a.ID
			}
		}
	}
	return nil
}

// Route finds one by id or name.
func (s *Store) Route(ctx context.Context, workspaceID, idOrName string) (domain.Route, error) {
	var r routeRow
	err := s.db.NewSelect().Model(&r).Where("workspace_id = ? AND (id = ? OR name = ?)", workspaceID, idOrName, idOrName).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Route{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Route{}, err
	}
	out := []domain.Route{r.toDomain()}
	return out[0], s.fillAppIDs(ctx, out)
}

// DeleteRoute removes a route.
func (s *Store) DeleteRoute(ctx context.Context, workspaceID, id string) error {
	return deleteOne(ctx, s.db.NewDelete().Model((*routeRow)(nil)).Where("workspace_id = ? AND id = ?", workspaceID, id))
}
