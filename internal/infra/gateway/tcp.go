package gateway

import (
	"context"
	"fmt"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
)

// tcpPortFree checks the server port a tcp route takes: within the ports
// this server lets tcp routes use, and no other route's.
func (g *Desk) tcpPortFree(ctx context.Context, rt domain.Route) error {
	if g.tcpPorts.Min == 0 {
		return domain.Invalid("protocol", "this server has no ports for tcp routes (routes.tcp_ports)")
	}
	if !g.tcpPorts.Allows(rt.ListenPort) {
		return domain.Invalid("listenPort", fmt.Sprintf("tcp routes take a port from %s on this server", g.tcpPorts))
	}
	all, err := g.store.Routes(ctx, "")
	if err != nil {
		return err
	}
	for _, o := range all {
		if o.TCP() && o.ListenPort == rt.ListenPort && !(o.WorkspaceID == rt.WorkspaceID && o.Name == rt.Name) {
			return domain.Invalid("listenPort", fmt.Sprintf("another route already takes port %d of the server", rt.ListenPort))
		}
	}
	return nil
}

// checkTCP connects to the service the way the route does and says whether
// it answered.
func (g *Desk) checkTCP(ctx context.Context, rt domain.Route) (Check, error) {
	c := Check{URL: fmt.Sprintf("tcp://<server>:%d", rt.ListenPort)}
	if g.services == nil {
		return c, desk.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, g.wakeTimeout) // a sleeping one wakes first
	defer cancel()
	conn, err := g.services.DialService(ctx, rt.WorkspaceID, rt.Service, rt.Port)
	if err != nil {
		c.Status, c.Note = 502, fmt.Sprintf("the service %s did not take the connection on port %d: %v", rt.Service, rt.Port, err)
		return c, nil
	}
	conn.Close()
	c.Status, c.Note = 200, fmt.Sprintf("the service %s took a connection on port %d", rt.Service, rt.Port)
	if g.router != nil {
		if open, n, problem := g.router.TCPState(rt.WorkspaceID, rt.Name); open {
			c.Note += fmt.Sprintf("; port %d of the server is open (%d connections now)", rt.ListenPort, n)
		} else if problem != "" {
			c.Note += "; but " + problem
		}
	}
	return c, nil
}

// tcpRouteObject is a tcp route as the catalog shows it: ready when its
// port is open and the service has a ready copy.
func (g *Desk) tcpRouteObject(ctx context.Context, rt domain.Route, spec resource.RouteSpec) resource.Object {
	status := &resource.Status{State: resource.StateReady, Summary: fmt.Sprintf(":%d → %s:%d", rt.ListenPort, rt.Service, rt.Port)}
	if g.services != nil {
		g.backendStatus(ctx, rt, status)
	}
	if g.router != nil && status.State == resource.StateReady {
		open, n, problem := g.router.TCPState(rt.WorkspaceID, rt.Name)
		switch {
		case open:
			status.Details = map[string]any{"connections": n}
		case problem != "":
			status.State, status.Reason, status.Message = resource.StateFailed, "PortClosed", problem
		}
	}
	return resource.Object{Kind: "route", Name: rt.Name, Project: g.records.ProjectName(ctx, rt.WorkspaceID, rt.ProjectID),
		Spec: resource.EncodeSpec(spec), Status: status,
		Meta: &resource.Meta{CreatedAt: rt.CreatedAt, UpdatedAt: rt.UpdatedAt, CreatedBy: rt.CreatedBy}}
}
