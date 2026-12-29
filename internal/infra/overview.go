package infra

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
)

// Tally counts a kind's resources by how they are doing: ok (ready), busy
// (progressing), bad (failed) and off (stopped, idle, unknown).
type Tally struct {
	Total int `json:"total"`
	OK    int `json:"ok"`
	Busy  int `json:"busy"`
	Bad   int `json:"bad"`
	Off   int `json:"off"`
}

func (t *Tally) add(state string) {
	t.Total++
	switch state {
	case resource.StateReady:
		t.OK++
	case resource.StateProgressing:
		t.Busy++
	case resource.StateFailed:
		t.Bad++
	default:
		t.Off++
	}
}

// Problem is a resource that failed, as the overview lists it.
type Problem struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// Summary is the first view of a workspace's infrastructure: every kind
// counted by state, its containers, and what failed. The web's overview,
// `capi infra status`, MCP and the assistant all read this one answer.
type Summary struct {
	Kinds      map[string]Tally `json:"kinds"`
	Containers Tally            `json:"containers"`
	// Failed lists what does not work, a container's copies left out (their
	// container is listed).
	Failed []Problem `json:"failed"`
	// Unavailable names the kinds this server cannot list (no container
	// engine, no router...).
	Unavailable []string `json:"unavailable,omitempty"`
}

// Summary counts the workspace's infrastructure.
func (m *Manager) Summary(ctx context.Context, ws string) (Summary, error) {
	return m.SummaryOf(ctx, ws, "")
}

// SummaryOf counts only what is in a project, as List does. What runs now is
// always the whole workspace's.
func (m *Manager) SummaryOf(ctx context.Context, ws, project string) (Summary, error) {
	out := Summary{Kinds: map[string]Tally{}, Failed: []Problem{}}
	for _, k := range resource.KindNames() {
		list, err := m.List(ctx, ws, k, project)
		if errors.Is(err, ErrUnavailable) {
			out.Unavailable = append(out.Unavailable, k)
			continue
		}
		if err != nil {
			return out, err
		}
		var t Tally
		for _, o := range list {
			st := resource.StateUnknown
			if o.Status != nil {
				st = o.Status.State
			}
			t.add(st)
			if st == resource.StateFailed && o.Meta.Owner == "" {
				out.Failed = append(out.Failed, Problem{Kind: o.Kind, Name: o.Name, Reason: o.Status.Reason, Message: o.Status.Message})
			}
		}
		out.Kinds[k] = t
	}
	cs, err := m.Containers(ctx, ws)
	if err != nil {
		return out, err
	}
	for _, c := range cs {
		out.Containers.Total++
		if c.State == "running" {
			out.Containers.OK++
		} else {
			out.Containers.Off++
		}
	}
	sort.Slice(out.Failed, func(i, j int) bool {
		if out.Failed[i].Kind != out.Failed[j].Kind {
			return out.Failed[i].Kind < out.Failed[j].Kind
		}
		return out.Failed[i].Name < out.Failed[j].Name
	})
	return out, nil
}

// Containers lists every container of the workspace: copies, job runs and
// the containers workflow steps start.
func (m *Manager) Containers(ctx context.Context, ws string) ([]container.Info, error) {
	if m.Engine == nil {
		return []container.Info{}, nil
	}
	list, err := m.Engine.List(ctx, map[string]string{container.LabelManaged: "true", container.LabelWorkspace: ws}, true)
	if list == nil {
		list = []container.Info{}
	}
	return list, err
}

// Container finds one of the workspace's containers by id or name; another
// workspace's is not found.
func (m *Manager) Container(ctx context.Context, ws, ref string) (container.Info, error) {
	if m.Engine == nil || ref == "" {
		return container.Info{}, domain.ErrNotFound
	}
	info, err := m.Engine.Inspect(ctx, ref)
	if err != nil || info.Labels[container.LabelWorkspace] != ws {
		return container.Info{}, domain.ErrNotFound
	}
	return info, nil
}

// ContainerLogs returns a container's last lines.
func (m *Manager) ContainerLogs(ctx context.Context, ws, ref string, tail int) ([]container.LogLine, error) {
	info, err := m.Container(ctx, ws, ref)
	if err != nil {
		return nil, err
	}
	lines, err := m.Engine.Logs(ctx, info.ID, tail)
	if lines == nil {
		lines = []container.LogLine{}
	}
	return lines, err
}

// ContainerAct stops, starts or removes a container. A stop of a stopped
// one, or a start of a running one, is refused: nothing would happen.
func (m *Manager) ContainerAct(ctx context.Context, ws, ref, action string) (container.Info, error) {
	info, err := m.Container(ctx, ws, ref)
	if err != nil {
		return info, err
	}
	running := info.State == "running" || info.State == container.StatePaused
	switch action {
	case "stop":
		if !running {
			return info, conflictf("container %s is not running", info.Name)
		}
		err = m.Engine.Stop(ctx, info.ID, -1) // its own stop timeout
	case "start":
		if running {
			return info, conflictf("container %s is already running", info.Name)
		}
		err = m.Engine.Start(ctx, info.ID)
	case "remove":
		return info, m.Engine.Remove(ctx, info.ID, true)
	default:
		return info, domain.Invalid("action", "action is stop, start or remove")
	}
	if err != nil {
		return info, err
	}
	if now, e := m.Engine.Inspect(ctx, info.ID); e == nil {
		info = now
	}
	return info, nil
}

func conflictf(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{domain.ErrConflict}, a...)...)
}
