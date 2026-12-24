package gateway

import (
	"context"
	"fmt"

	"capivaraflow/internal/domain"
)

// PortsFree checks the server ports a container asks for: within those this
// server lets containers publish, and no other container's.
func (g *Desk) PortsFree(ctx context.Context, ws, name string, ports []domain.PublishedPort) error {
	if len(ports) == 0 {
		return nil
	}
	if g.tcpPorts.Min == 0 {
		return domain.Invalid("publish", "this server has no ports for containers to publish (routes.tcp_ports)")
	}
	all, err := g.services.Published(ctx, "")
	if err != nil {
		return err
	}
	for _, p := range ports {
		if !g.tcpPorts.Allows(p.Server) {
			return domain.Invalid("publish", fmt.Sprintf("this server lets containers publish the ports %s: write one of them before the container's, like \"%d:%d\"", g.tcpPorts, g.tcpPorts.Min, p.Port))
		}
		for _, o := range all {
			if o.ListenPort == p.Server && !(o.WorkspaceID == ws && o.Service == name) {
				return domain.Invalid("publish", fmt.Sprintf("another container already publishes port %d of the server", p.Server))
			}
		}
	}
	return nil
}

// PortState is how a published port is doing: open, with how many
// connections, or why it is not.
func (g *Desk) PortState(server int) (open bool, conns int64, problem string) {
	if g.router == nil {
		return false, 0, ""
	}
	return g.router.TCPState(server)
}
