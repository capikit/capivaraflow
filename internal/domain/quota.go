package domain

import (
	"fmt"
	"strings"
	"time"
)

// Quota caps what a workspace's applications may use in all, like a
// Kubernetes ResourceQuota: total CPUs and memory (limit × replicas) and
// the number of replicas. Zero means no cap. Instance administrators set
// it; the workspace's own members cannot raise it.
type Quota struct {
	CPUs      float64    `json:"cpus,omitempty"`
	MemoryMB  int64      `json:"memoryMb,omitempty"`
	Replicas  int        `json:"replicas,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

// Empty reports a workspace without caps.
func (q Quota) Empty() bool { return q.CPUs <= 0 && q.MemoryMB <= 0 && q.Replicas <= 0 }

// Validate refuses negative caps.
func (q Quota) Validate() error {
	if q.CPUs < 0 || q.MemoryMB < 0 || q.Replicas < 0 {
		return Invalid("quota", "caps cannot be negative (0 means no cap)")
	}
	return nil
}

// Usage is what applications take from a quota.
type Usage struct {
	CPUs     float64 `json:"cpus"`
	MemoryMB int64   `json:"memoryMb"`
	Replicas int     `json:"replicas"`
}

// Add sums two usages.
func (u Usage) Add(o Usage) Usage {
	return Usage{CPUs: u.CPUs + o.CPUs, MemoryMB: u.MemoryMB + o.MemoryMB, Replicas: u.Replicas + o.Replicas}
}

// ServiceUsage is what an application takes: its limits times its replicas.
func ServiceUsage(s Service) Usage {
	n := s.Replicas
	if n < 0 {
		n = 0
	}
	return Usage{CPUs: s.CPUs * float64(n), MemoryMB: s.MemoryMB * int64(n), Replicas: n}
}

// NeedsLimits says which limits a quota requires every application and job
// to set: without a limit nothing could be counted against the cap.
func (q Quota) NeedsLimits(kind string, cpus float64, memoryMB int64) error {
	var miss []string
	if q.MemoryMB > 0 && memoryMB <= 0 {
		miss = append(miss, fmt.Sprintf("a memory limit (memoryMb; the workspace may use %d MB in all)", q.MemoryMB))
	}
	if q.CPUs > 0 && cpus <= 0 {
		miss = append(miss, fmt.Sprintf("a CPU limit (cpus; the workspace may use %g in all)", q.CPUs))
	}
	if len(miss) == 0 {
		return nil
	}
	return Invalid("quota", "this workspace has a quota, so the "+kind+" needs "+strings.Join(miss, " and "))
}

// Allow checks a change from before to after (the workspace's usage
// without and with it). A change that does not grow a capped resource is
// always allowed, so a workspace over a lowered quota can still shrink.
func (q Quota) Allow(before, after Usage) error {
	var over []string
	if q.CPUs > 0 && after.CPUs > q.CPUs+1e-9 && after.CPUs > before.CPUs+1e-9 {
		over = append(over, fmt.Sprintf("%g CPUs of %g", after.CPUs, q.CPUs))
	}
	if q.MemoryMB > 0 && after.MemoryMB > q.MemoryMB && after.MemoryMB > before.MemoryMB {
		over = append(over, fmt.Sprintf("%d MB of memory of %d", after.MemoryMB, q.MemoryMB))
	}
	if q.Replicas > 0 && after.Replicas > q.Replicas && after.Replicas > before.Replicas {
		over = append(over, fmt.Sprintf("%d copies of %d", after.Replicas, q.Replicas))
	}
	if len(over) == 0 {
		return nil
	}
	return Invalid("quota", "over the workspace's quota: this would use "+strings.Join(over, ", ")+
		"; lower the limits or the copies, or ask an administrator of the server to raise the quota")
}
