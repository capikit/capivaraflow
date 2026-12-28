package agent

import (
	"context"
	"errors"
	"fmt"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
)

// InfraOverview is what the assistant reads about the workspace's
// infrastructure beyond its resources: the overview, the containers, the
// quota and the recent events (infra.Manager), the same answers the API
// gives the web, capi and MCP.
type InfraOverview interface {
	Summary(ctx context.Context, ws string) (infra.Summary, error)
	Containers(ctx context.Context, ws string) ([]container.Info, error)
	Container(ctx context.Context, ws, ref string) (container.Info, error)
	ContainerLogs(ctx context.Context, ws, ref string, tail int) ([]container.LogLine, error)
	ContainerAct(ctx context.Context, ws, ref, action string) (container.Info, error)
	Quota(ctx context.Context, ws string) (infra.QuotaView, error)
	Usage(ctx context.Context, ws string) (infra.UsageReport, error)
	Events(ctx context.Context, q domain.InfraEventQuery) ([]domain.InfraEvent, error)
}

func (r *run) overviewOrErr() (InfraOverview, error) {
	o, ok := r.a.infra.(InfraOverview)
	if r.a.infra == nil || !ok {
		return nil, errors.New("infrastructure is not available on this server")
	}
	return o, nil
}

func (r *run) infraOverview(map[string]any) (any, error) {
	o, err := r.overviewOrErr()
	if err != nil {
		return nil, err
	}
	return o.Summary(r.ctx, r.wsID)
}

func (r *run) infraEvents(in map[string]any) (any, error) {
	o, err := r.overviewOrErr()
	if err != nil {
		return nil, err
	}
	q := domain.InfraEventQuery{WorkspaceID: r.wsID, Kind: s(in, "kind"), Limit: 50}
	if w, _ := in["warnings"].(bool); w {
		q.Type = domain.EventWarning
	}
	if n, ok := in["limit"].(float64); ok && n > 0 && n <= 500 {
		q.Limit = int(n)
	}
	ev, err := o.Events(r.ctx, q)
	if err != nil {
		return nil, err
	}
	return map[string]any{"events": ev}, nil
}

// containerRow is a container as the assistant sees it, with its usage
// when the server measures it.
type containerRow struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Image       string  `json:"image"`
	State       string  `json:"state"`
	Workflow    string  `json:"workflow,omitempty"`
	CPUPercent  float64 `json:"cpuPercent,omitempty"`
	MemoryBytes int64   `json:"memoryBytes,omitempty"`
}

func (r *run) listContainers(map[string]any) (any, error) {
	o, err := r.overviewOrErr()
	if err != nil {
		return nil, err
	}
	list, err := o.Containers(r.ctx, r.wsID)
	if err != nil {
		return nil, err
	}
	use := map[string]container.Usage{}
	if rep, err := o.Usage(r.ctx, r.wsID); err == nil && rep.Available {
		for _, u := range rep.Containers {
			use[u.ID] = u
		}
	}
	rows := make([]containerRow, 0, len(list))
	for _, c := range list {
		u := use[c.ID]
		rows = append(rows, containerRow{ID: c.ID, Name: c.Name, Image: c.Image, State: c.State,
			Workflow: c.Labels[container.LabelWorkflow], CPUPercent: u.CPUPercent, MemoryBytes: u.MemoryBytes})
	}
	return map[string]any{"containers": rows}, nil
}

func (r *run) containerLogs(in map[string]any) (any, error) {
	o, err := r.overviewOrErr()
	if err != nil {
		return nil, err
	}
	tail := 300
	if n, ok := in["tail"].(float64); ok && n > 0 && n <= 5000 {
		tail = int(n)
	}
	return o.ContainerLogs(r.ctx, r.wsID, s(in, "container"), tail)
}

func (r *run) containerAction(in map[string]any) (any, error) {
	o, err := r.overviewOrErr()
	if err != nil {
		return nil, err
	}
	ref, action := s(in, "container"), s(in, "action")
	switch action {
	case "stop", "start", "remove":
	default:
		return nil, fmt.Errorf("action is stop, start or remove")
	}
	if err := r.blockedInPlan(); err != nil {
		return nil, err
	}
	info, err := o.Container(r.ctx, r.wsID, ref)
	if err != nil {
		return nil, err // not this workspace's, or not there
	}
	if err := r.approveInfra(fmt.Sprintf("%s container %s (%s)", action, info.Name, info.Image), nil, action == "remove"); err != nil {
		return nil, err
	}
	if info, err = o.ContainerAct(r.ctx, r.wsID, ref, action); err != nil {
		return nil, err
	}
	_ = r.a.store.Audit(r.ctx, domain.AuditEvent{WorkspaceID: r.wsID, UserID: r.user.ID, Actor: domain.ActorAgent,
		Action: "infra.container." + map[string]string{"stop": "stopped", "start": "started", "remove": "removed"}[action],
		Target: info.Name, TargetName: info.Name, Via: "assistant"})
	if action == "remove" {
		return map[string]any{"removed": info.Name}, nil
	}
	return map[string]any{"name": info.Name, "state": info.State}, nil
}

func (r *run) getQuota(map[string]any) (any, error) {
	o, err := r.overviewOrErr()
	if err != nil {
		return nil, err
	}
	return o.Quota(r.ctx, r.wsID)
}
