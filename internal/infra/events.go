package infra

import (
	"context"

	"capivaraflow/internal/domain"
)

// Events lists a workspace's infrastructure events, most recent first.
func (m *Manager) Events(ctx context.Context, q domain.InfraEventQuery) ([]domain.InfraEvent, error) {
	// Containers are kept as the events of an application.
	if q.Kind == "container" {
		q.Kind = domain.EventKindApplication
	}
	switch q.Kind {
	case "", domain.EventKindApplication, domain.EventKindJob, domain.EventKindDomain, domain.EventKindImage:
	default:
		return nil, domain.Invalid("kind", "kind is container, job, domain or image")
	}
	switch q.Type {
	case "", domain.EventNormal, domain.EventWarning:
	default:
		return nil, domain.Invalid("type", "type is normal or warning")
	}
	out, err := m.Recorder.List(ctx, q)
	if out == nil {
		out = []domain.InfraEvent{}
	}
	return out, err
}

// ObjectEvents lists the events of one application, job or domain (by id
// or name), most recent first.
func (m *Manager) ObjectEvents(ctx context.Context, ws, kind, ref string, q domain.InfraEventQuery) ([]domain.InfraEvent, error) {
	var id string
	switch kind {
	case domain.EventKindApplication:
		svc, err := m.Store.Service(ctx, ws, ref)
		if err != nil {
			return nil, err
		}
		id = svc.ID
	case domain.EventKindJob:
		j, err := m.Store.Job(ctx, ws, ref)
		if err != nil {
			return nil, err
		}
		id = j.ID
	case domain.EventKindDomain:
		r, err := m.Store.InfraResource(ctx, ws, "domain", ref)
		if err != nil {
			return nil, err
		}
		id = r.ID
	default:
		return nil, domain.Invalid("kind", "kind is container, job, domain or image")
	}
	q.WorkspaceID, q.Kind, q.ObjectID = ws, kind, id
	return m.Events(ctx, q)
}
