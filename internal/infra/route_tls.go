package infra

import "capivaraflow/internal/domain"

// RouteViews adds each route's HTTPS certificate status, for the API, the
// CLI and the interface.
func (m *Manager) RouteViews(list []domain.Route) []domain.RouteView {
	out := make([]domain.RouteView, len(list))
	for i, rt := range list {
		out[i] = domain.RouteView{Route: rt}
		if m != nil && m.Routes != nil {
			out[i].TLSStatus = m.Routes.TLSStatus(rt)
		}
	}
	return out
}
