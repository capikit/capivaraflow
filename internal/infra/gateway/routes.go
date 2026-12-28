package gateway

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/store"
)

// Routes is everything that answers from outside, in one workspace or in
// all ("" ): each path of each domain, and each published port. The router
// reads it on every change, so nothing about where visitors go is written
// twice.
func (g *Desk) Routes(ctx context.Context, ws string) ([]domain.Route, error) {
	var rows []store.InfraResource
	var err error
	if ws == "" {
		rows, err = g.records.Everywhere(ctx, "domain")
	} else {
		rows, err = g.records.Rows(ctx, ws, "domain")
	}
	if err != nil {
		return nil, err
	}
	var out []domain.Route
	for _, r := range rows {
		list, err := routesOf(r)
		if err != nil || len(list) == 0 {
			// Kept for later, or a row nobody can read (it was checked when
			// saved): the name is taken all the same, and nothing answers.
			list = []domain.Route{{WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, Name: r.Name, Host: r.Name, Path: "/", Nowhere: true}}
		}
		for i := range list {
			if list[i].App == "" {
				continue
			}
			if a, err := g.app(ctx, r.WorkspaceID, list[i].App); err == nil {
				list[i].AppID = a.ID
			}
		}
		out = append(out, list...)
	}
	if g.services == nil {
		return out, nil
	}
	ports, err := g.services.Published(ctx, ws)
	return append(out, ports...), err
}

// Reload makes a change of where visitors go take effect.
func (g *Desk) Reload(ctx context.Context) error {
	if g.router == nil {
		return nil
	}
	return g.router.Reload(ctx)
}

// domainObject is a domain with how it is doing: where it leads, whether
// something answers there, and its certificate.
func (g *Desk) domainObject(ctx context.Context, r store.InfraResource) resource.Object {
	o := g.records.Object(ctx, r)
	routes, err := routesOf(r)
	st := &resource.Status{State: resource.StateReady}
	o.Status = st
	switch {
	case err != nil:
		st.State, st.Reason, st.Message = resource.StateFailed, "BadDomain", err.Error()
		return o
	case len(routes) == 0:
		st.State, st.Reason, st.Summary = resource.StateIdle, "LeadsNowhere", "leads nowhere yet"
		return o
	}
	details := map[string]any{}
	st.Details = details
	var leads []string
	for i, rt := range routes {
		to := leadsTo(rt)
		if rt.Path != "/" {
			to = rt.Path + " → " + to
		}
		leads = append(leads, to)
		if st.State != resource.StateReady {
			continue
		}
		g.targetStatus(ctx, rt, st)
		if i == 0 && g.router != nil {
			if cert := g.router.TLSStatus(rt); cert != nil {
				details["tls"] = cert
				if cert.State == "error" && st.State == resource.StateReady {
					st.State, st.Reason, st.Message = resource.StateFailed, "CertificateError", cert.Error
				}
			}
		}
	}
	st.Summary = strings.Join(leads, ", ")
	if len(routes) == 1 && routes[0].Path == "/" {
		st.Summary = "→ " + st.Summary
	}
	if g.guarded != nil {
		if v := g.guarded(r.WorkspaceID, r.Name); v != nil {
			details["visitors"] = v
		}
	}
	return o
}

// leadsTo says in words where a route goes.
func leadsTo(rt domain.Route) string {
	switch {
	case rt.Panel:
		return "capivaraflow's panel"
	case rt.Redirect != "":
		return rt.Redirect
	case rt.App != "":
		return "app " + rt.App
	case len(rt.Split) > 0:
		var parts []string
		for _, b := range rt.Split {
			parts = append(parts, fmt.Sprintf("%s (%d)", b.Service, b.Weight))
		}
		return strings.Join(parts, " and ")
	}
	return rt.Service
}

// targetStatus says what is wrong with what a route leads to, when
// something is.
func (g *Desk) targetStatus(ctx context.Context, rt domain.Route, st *resource.Status) {
	if rt.Redirect != "" {
		if g.router != nil && g.router.Circles(rt) {
			st.State, st.Reason, st.Message = resource.StateFailed, "Circles", "it sends its visitors to "+rt.Redirect+", which sends them back"
		}
		return
	}
	if rt.App != "" {
		if _, err := g.app(ctx, rt.WorkspaceID, rt.App); err != nil {
			st.State, st.Reason, st.Message = resource.StateFailed, "TargetGone", "it leads to the app "+rt.App+", which is gone"
		}
		return
	}
	if g.services == nil {
		return
	}
	for _, b := range rt.Backends() {
		if b.Weight == 0 && len(rt.Split) > 0 {
			continue
		}
		ready, found := g.services.Answering(ctx, rt.WorkspaceID, b.Service)
		switch {
		case !found:
			st.State, st.Reason, st.Message = resource.StateFailed, "TargetGone", "it leads to "+b.Service+", which is gone"
			return
		case ready == 0:
			st.State, st.Reason, st.Message = resource.StateProgressing, "NoReadyCopies", "no copy of "+b.Service+" is ready to answer"
			return
		}
	}
}

// sinceArg reads "since" (15m, 1h, 7d) as the time that far back; def when
// it is missing (0: no limit).
func sinceArg(args map[string]any, def time.Duration) (time.Time, error) {
	text := strings.TrimSpace(desk.ArgString(args, "since"))
	d := def
	if text != "" {
		var err error
		if n, ok := strings.CutSuffix(text, "d"); ok {
			var days int
			days, err = strconv.Atoi(n)
			d = time.Duration(days) * 24 * time.Hour
		} else {
			d, err = time.ParseDuration(text)
		}
		if err != nil || d <= 0 {
			return time.Time{}, domain.Invalid("since", "how far back, like 15m, 1h or 7d")
		}
	}
	if d == 0 {
		return time.Time{}, nil
	}
	return time.Now().Add(-d), nil
}
