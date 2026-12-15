package infra

import (
	"context"
	"errors"
	"sort"

	"capivaraflow/internal/container"
	"capivaraflow/internal/orchestrator"
)

// UsageReport is what a workspace's running containers use now, like
// "kubectl top": per container and summed per application.
type UsageReport struct {
	// Available is false when the engine cannot measure containers (the
	// built-in engine without a delegated cgroup); Note says why.
	Available    bool              `json:"available"`
	Note         string            `json:"note,omitempty"`
	Containers   []container.Usage `json:"containers"`
	Applications []AppUsage        `json:"applications"`
}

// AppUsage sums the measured copies of an application.
type AppUsage struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Replicas    int     `json:"replicas"` // copies measured
	CPUPercent  float64 `json:"cpuPercent"`
	MemoryBytes int64   `json:"memoryBytes"`
	// MemoryLimitBytes sums the copies' limits; 0 when any has none.
	MemoryLimitBytes int64 `json:"memoryLimitBytes,omitempty"`
}

// The fixed notes of an unavailable report, translated by the interface by
// their text (lib/i18n/dict.ts): change them there too.
const (
	noteNoContainers = "containers are unavailable on this server"
	noteNoUsage      = "resource usage needs cgroups delegated to capivaraflow"
)

// Usage measures the workspace's running containers.
func (m *Manager) Usage(ctx context.Context, ws string) (UsageReport, error) {
	rep := UsageReport{Containers: []container.Usage{}, Applications: []AppUsage{}}
	if m.Engine == nil {
		rep.Note = noteNoContainers
		return rep, nil
	}
	ur, ok := m.Engine.(container.UsageReader)
	if !ok {
		rep.Note = noteNoUsage
		return rep, nil
	}
	list, err := m.Engine.List(ctx, map[string]string{container.LabelManaged: "true", container.LabelWorkspace: ws}, false)
	if err != nil {
		return rep, err
	}
	ids := make([]string, 0, len(list))
	owner := map[string]string{}
	for _, c := range list {
		ids = append(ids, c.ID)
		owner[c.ID] = c.Labels[orchestrator.LabelService]
	}
	usage, err := ur.Usage(ctx, ids)
	if errors.Is(err, container.ErrUsageUnavailable) {
		rep.Note = noteNoUsage
		return rep, nil
	}
	if err != nil {
		return rep, err
	}
	rep.Available, rep.Containers = true, usage
	if usage == nil {
		rep.Containers = []container.Usage{}
	}
	names := map[string]string{}
	if svcs, err := m.Store.Services(ctx, ws, ""); err == nil {
		for _, s := range svcs {
			names[s.ID] = s.Name
		}
	}
	rep.Applications = sumByApplication(usage, owner, names)
	return rep, nil
}

// sumByApplication adds up the copies of each application.
func sumByApplication(usage []container.Usage, owner, names map[string]string) []AppUsage {
	byApp := map[string]*AppUsage{}
	unlimited := map[string]bool{}
	for _, u := range usage {
		id := owner[u.ID]
		if id == "" || names[id] == "" {
			continue
		}
		a := byApp[id]
		if a == nil {
			a = &AppUsage{ID: id, Name: names[id]}
			byApp[id] = a
		}
		a.Replicas++
		a.CPUPercent += u.CPUPercent
		a.MemoryBytes += u.MemoryBytes
		if u.MemoryLimitBytes == 0 {
			unlimited[id] = true
		}
		a.MemoryLimitBytes += u.MemoryLimitBytes
	}
	out := make([]AppUsage, 0, len(byApp))
	for id, a := range byApp {
		if unlimited[id] {
			a.MemoryLimitBytes = 0
		}
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
