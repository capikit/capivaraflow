package infra

import (
	"context"
	"fmt"

	"capivaraflow/internal/domain"
)

// QuotaView is a workspace's quota and what its applications use of it.
type QuotaView struct {
	Quota domain.Quota `json:"quota"`
	Used  domain.Usage `json:"used"`
	// Unlimited lists applications without a limit the quota caps (made
	// before the quota was set): they are not counted until they get one.
	Unlimited []string `json:"unlimited,omitempty"`
}

// Quota reports a workspace's quota and usage.
func (m *Manager) Quota(ctx context.Context, ws string) (QuotaView, error) {
	q, err := m.Store.Quota(ctx, ws)
	if err != nil {
		return QuotaView{}, err
	}
	v := QuotaView{Quota: q}
	svcs, err := m.Store.Services(ctx, ws, "")
	if err != nil {
		return v, err
	}
	for _, s := range svcs {
		v.Used = v.Used.Add(domain.ServiceUsage(s))
		if s.Replicas > 0 && ((q.MemoryMB > 0 && s.MemoryMB <= 0) || (q.CPUs > 0 && s.CPUs <= 0)) {
			v.Unlimited = append(v.Unlimited, s.Name)
		}
	}
	return v, nil
}

// SetQuota sets or (empty) removes a workspace's quota. Lowering it below
// what is in use stops nothing: changes that grow usage are refused until
// the workspace is back under it.
func (m *Manager) SetQuota(ctx context.Context, ws string, q domain.Quota) (QuotaView, error) {
	if err := q.Validate(); err != nil {
		return QuotaView{}, err
	}
	if _, err := m.Store.SaveQuota(ctx, ws, q); err != nil {
		return QuotaView{}, err
	}
	return m.Quota(ctx, ws)
}

// checkJobQuota refuses a job that could never run under the workspace's
// quota: without the limits it caps, or bigger than the whole quota.
func (m *Manager) checkJobQuota(ctx context.Context, j domain.Job) error {
	q, err := m.Store.Quota(ctx, j.WorkspaceID)
	if err != nil || q.Empty() {
		return err
	}
	if err := q.NeedsLimits("job", j.CPUs, j.MemoryMB); err != nil {
		return err
	}
	if q.MemoryMB > 0 && j.MemoryMB > q.MemoryMB {
		return domain.Invalid("memoryMb", fmt.Sprintf("the job asks for %d MB but the workspace may use %d MB in all", j.MemoryMB, q.MemoryMB))
	}
	if q.CPUs > 0 && j.CPUs > q.CPUs {
		return domain.Invalid("cpus", fmt.Sprintf("the job asks for %g CPUs but the workspace may use %g in all", j.CPUs, q.CPUs))
	}
	return nil
}
