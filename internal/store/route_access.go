package store

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// The access log of routes (domain.RouteAccess), written in batches by
// routing's recorder and read by the route's logs and usage.

type routeAccessRow struct {
	bun.BaseModel `bun:"table:route_access"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Route         string    `bun:",notnull,type:varchar(64)"`
	At            time.Time `bun:",notnull"`
	Method        string    `bun:",notnull,type:varchar(16)"`
	Host          string    `bun:",notnull,type:varchar(255)"`
	Path          string    `bun:",notnull,type:varchar(512)"`
	Status        int       `bun:",notnull"`
	DurationMs    int64     `bun:",notnull"`
	Bytes         int64     `bun:",notnull"`
	IP            string    `bun:",notnull,type:varchar(64)"`
	TLS           bool      `bun:",notnull"`
	Agent         string    `bun:",notnull,type:varchar(255)"`
	Service       string    `bun:",notnull,type:varchar(64)"`
}

// cut keeps s within n bytes, without splitting a character. Bytes that are
// not UTF-8 (a path or User-Agent can carry anything) are replaced first:
// Postgres and MySQL reject such text, and with it the whole batch.
func cut(s string, n int) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

// SaveRouteAccess stores a batch of requests.
func (s *Store) SaveRouteAccess(ctx context.Context, list []domain.RouteAccess) error {
	if len(list) == 0 {
		return nil
	}
	rows := make([]routeAccessRow, len(list))
	for i, a := range list {
		if a.ID == "" {
			a.ID = domain.NewID()
		}
		rows[i] = routeAccessRow{ID: a.ID, WorkspaceID: a.WorkspaceID, Route: cut(a.Route, 64), At: a.At.UTC(), Method: cut(a.Method, 16),
			Host: cut(a.Host, 255), Path: cut(a.Path, 512), Status: a.Status, DurationMs: a.DurationMs, Bytes: a.Bytes,
			IP: cut(a.IP, 64), TLS: a.TLS, Agent: cut(a.Agent, 255), Service: cut(a.Service, 64)}
	}
	_, err := s.db.NewInsert().Model(&rows).Exec(ctx)
	return err
}

// RouteAccess reads a workspace's access log, newest first.
func (s *Store) RouteAccess(ctx context.Context, ws string, q domain.RouteAccessQuery) ([]domain.RouteAccess, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 100
	}
	var rows []routeAccessRow
	sel := s.rd.NewSelect().Model(&rows).Where("workspace_id = ?", ws).Order("at DESC", "id DESC").Limit(int64(q.Limit))
	if q.Route != "" {
		sel = sel.Where("route = ?", q.Route)
	}
	if !q.Since.IsZero() {
		sel = sel.Where("at >= ?", q.Since.UTC())
	}
	if q.Path != "" {
		// SUBSTR rather than LIKE: no escaping rules that differ by database.
		sel = sel.Where("SUBSTR(path, 1, ?) = ?", len(q.Path), q.Path)
	}
	if st := strings.ToLower(strings.TrimSpace(q.Status)); st != "" {
		if len(st) == 3 && strings.HasSuffix(st, "xx") && st[0] >= '1' && st[0] <= '5' {
			lo := int(st[0]-'0') * 100
			sel = sel.Where("status >= ? AND status < ?", lo, lo+100)
		} else if code, err := strconv.Atoi(st); err == nil {
			sel = sel.Where("status = ?", code)
		} else {
			return nil, domain.Invalid("status", "a class like 5xx or a code like 404")
		}
	}
	if err := sel.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.RouteAccess, len(rows))
	for i, r := range rows {
		out[i] = domain.RouteAccess{ID: r.ID, WorkspaceID: r.WorkspaceID, Route: r.Route, At: r.At, Method: r.Method, Host: r.Host,
			Path: r.Path, Status: r.Status, DurationMs: r.DurationMs, Bytes: r.Bytes, IP: r.IP, TLS: r.TLS, Agent: r.Agent, Service: r.Service}
	}
	return out, nil
}

// RouteUsage sums the requests of a workspace's routes since a time, by route.
func (s *Store) RouteUsage(ctx context.Context, ws string, since time.Time) ([]domain.RouteUsage, error) {
	var rows []struct {
		Route        string    `bun:"route"`
		Requests     int64     `bun:"requests"`
		ClientErrors int64     `bun:"client_errors"`
		Errors       int64     `bun:"errors"`
		Bytes        int64     `bun:"bytes"`
		TotalMs      int64     `bun:"total_ms"`
		MaxMs        int64     `bun:"max_ms"`
		Last         time.Time `bun:"last"`
	}
	err := s.rd.NewSelect().TableExpr("route_access").
		ColumnExpr("route").
		ColumnExpr("COUNT(*) AS requests").
		ColumnExpr("SUM(CASE WHEN status >= 400 AND status < 500 THEN 1 ELSE 0 END) AS client_errors").
		ColumnExpr("SUM(CASE WHEN status >= 500 THEN 1 ELSE 0 END) AS errors").
		ColumnExpr("SUM(bytes) AS bytes").
		ColumnExpr("SUM(duration_ms) AS total_ms").
		ColumnExpr("MAX(duration_ms) AS max_ms").
		ColumnExpr("MAX(at) AS last").
		Where("workspace_id = ?", ws).Where("at >= ?", since.UTC()).
		GroupExpr("route").OrderExpr("route ASC").Scan(ctx, &rows)
	if err != nil {
		return nil, err
	}
	out := make([]domain.RouteUsage, len(rows))
	for i, r := range rows {
		out[i] = domain.RouteUsage{Route: r.Route, Requests: r.Requests, ClientErrors: r.ClientErrors, Errors: r.Errors,
			Bytes: r.Bytes, MaxMs: r.MaxMs, Last: r.Last}
		if r.Requests > 0 {
			out[i].AvgMs = r.TotalMs / r.Requests
		}
	}
	return out, nil
}

// PruneRouteAccess deletes requests older than before.
func (s *Store) PruneRouteAccess(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.NewDelete().TableExpr("route_access").Where("at < ?", before.UTC()).Exec(ctx)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// DeleteRouteAccess forgets a route's requests (when the route is deleted).
func (s *Store) DeleteRouteAccess(ctx context.Context, ws, route string) error {
	_, err := s.db.NewDelete().TableExpr("route_access").Where("workspace_id = ? AND route = ?", ws, route).Exec(ctx)
	return err
}
