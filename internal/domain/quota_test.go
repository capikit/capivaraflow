package domain

import "testing"

func TestQuotaAllow(t *testing.T) {
	q := Quota{MemoryMB: 1024, Replicas: 3}
	if err := q.Allow(Usage{}, Usage{MemoryMB: 1024, Replicas: 2}); err != nil {
		t.Fatalf("within: %v", err)
	}
	if err := q.Allow(Usage{MemoryMB: 512}, Usage{MemoryMB: 1536, Replicas: 3}); err == nil {
		t.Fatal("over memory was allowed")
	}
	// Over a lowered quota, shrinking is still allowed.
	if err := q.Allow(Usage{MemoryMB: 4096, Replicas: 8}, Usage{MemoryMB: 2048, Replicas: 4}); err != nil {
		t.Fatalf("shrinking: %v", err)
	}
	if err := q.NeedsLimits("application", 0, 0); err == nil {
		t.Fatal("missing memory limit was allowed")
	}
	if err := (Quota{Replicas: 2}).NeedsLimits("application", 0, 0); err != nil {
		t.Fatalf("replicas-only quota needs no limits: %v", err)
	}
	if u := ServiceUsage(Service{Replicas: 3, MemoryMB: 256, CPUs: 0.5}); u.MemoryMB != 768 || u.CPUs != 1.5 || u.Replicas != 3 {
		t.Fatalf("usage %+v", u)
	}
}
