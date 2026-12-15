package container

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Usage is what a running container uses now, like "kubectl top": CPU as a
// rate over the last interval and memory as its working set.
type Usage struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// CPUPercent is CPU time per wall time: 100 is one core busy.
	CPUPercent float64 `json:"cpuPercent"`
	// MemoryBytes is the working set: memory in use minus the file cache
	// the kernel can drop (what the kubelet reports).
	MemoryBytes int64 `json:"memoryBytes"`
	// MemoryLimitBytes and CPULimit are the container's limits, 0 when none.
	MemoryLimitBytes int64   `json:"memoryLimitBytes,omitempty"`
	CPULimit         float64 `json:"cpuLimit,omitempty"`
}

// UsageReader is implemented by engines that can measure containers.
type UsageReader interface {
	// Usage measures the running containers among ids; the ones it cannot
	// measure are left out. ErrUsageUnavailable means it measures none.
	Usage(ctx context.Context, ids []string) ([]Usage, error)
}

// ErrUsageUnavailable means the engine cannot measure containers here
// (the built-in engine without a delegated cgroup).
var ErrUsageUnavailable = errors.New("resource usage is not available")

// rawUsage is one reading of a container's counters.
type rawUsage struct {
	cpuUsec  uint64 // CPU time used since the container started
	memory   int64
	memLimit int64
	cpuLimit float64
}

type cpuSample struct {
	at   time.Time
	usec uint64
}

// usageSampler turns cumulative CPU counters into rates, the way cAdvisor
// keeps the previous sample of each container: a reading is compared with
// the last one kept when that is recent enough, and with a second reading
// a moment later otherwise.
type usageSampler struct {
	mu   sync.Mutex
	last map[string]cpuSample
}

const (
	// sampleMinAge and sampleMaxAge bound the age of a kept sample a new
	// reading is compared with: too close is noise, too old is a stale average.
	sampleMinAge = 500 * time.Millisecond
	sampleMaxAge = 2 * time.Minute
	// sampleWait is the pause before a second reading when no sample is kept.
	sampleWait = 300 * time.Millisecond
)

// CPUPercent is the CPU used between two readings of a cumulative counter
// (microseconds), per wall time: 100 is one core busy for the whole time.
// A counter that went back (the container restarted) or no elapsed time
// gives 0.
func CPUPercent(prevUsec, curUsec uint64, elapsed time.Duration) float64 {
	if elapsed <= 0 || curUsec < prevUsec {
		return 0
	}
	return float64(curUsec-prevUsec) / float64(elapsed.Microseconds()) * 100
}

// measure reads every id, compares with kept samples or reads again after
// sampleWait, and keeps the newest readings for the next call.
func (s *usageSampler) measure(ctx context.Context, ids []string, names map[string]string, read func(id string) (rawUsage, bool)) []Usage {
	s.mu.Lock()
	if s.last == nil {
		s.last = map[string]cpuSample{}
	}
	s.mu.Unlock()
	type reading struct {
		raw rawUsage
		at  time.Time
	}
	first := map[string]reading{}
	var again []string
	for _, id := range ids {
		raw, ok := read(id)
		if !ok {
			continue
		}
		now := time.Now()
		first[id] = reading{raw, now}
		s.mu.Lock()
		prev, kept := s.last[id]
		s.mu.Unlock()
		if age := now.Sub(prev.at); !kept || age < sampleMinAge || age > sampleMaxAge || raw.cpuUsec < prev.usec {
			again = append(again, id)
		}
	}
	if len(again) > 0 {
		t := time.NewTimer(sampleWait)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil
		case <-t.C:
		}
	}
	second := map[string]bool{}
	for _, id := range again {
		raw, ok := read(id)
		if !ok {
			delete(first, id)
			continue
		}
		s.mu.Lock()
		s.last[id] = cpuSample{first[id].at, first[id].raw.cpuUsec}
		s.mu.Unlock()
		first[id] = reading{raw, time.Now()}
		second[id] = true
	}
	out := make([]Usage, 0, len(first))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		r, ok := first[id]
		if !ok {
			continue
		}
		prev := s.last[id]
		out = append(out, Usage{ID: id, Name: names[id], CPUPercent: CPUPercent(prev.usec, r.raw.cpuUsec, r.at.Sub(prev.at)),
			MemoryBytes: r.raw.memory, MemoryLimitBytes: r.raw.memLimit, CPULimit: r.raw.cpuLimit})
		s.last[id] = cpuSample{r.at, r.raw.cpuUsec}
	}
	// Forget containers not seen for a while.
	for id, smp := range s.last {
		if time.Since(smp.at) > 2*sampleMaxAge {
			delete(s.last, id)
		}
	}
	return out
}

// parseFlatKeyed reads a cgroup v2 "flat keyed" file (cpu.stat,
// memory.stat): one "key value" per line.
func parseFlatKeyed(r io.Reader) map[string]uint64 {
	out := map[string]uint64{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		if !ok {
			continue
		}
		if n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64); err == nil {
			out[k] = n
		}
	}
	return out
}

// workingSet is memory in use minus the inactive file cache, never below 0.
func workingSet(current int64, stat map[string]uint64) int64 {
	inactive := int64(stat["inactive_file"])
	if inactive > current {
		return 0
	}
	return current - inactive
}

// parseCPUMax reads cpu.max ("QUOTA PERIOD", or "max PERIOD" for none) as
// cores.
func parseCPUMax(s string) float64 {
	f := strings.Fields(s)
	if len(f) != 2 || f[0] == "max" {
		return 0
	}
	q, err1 := strconv.ParseFloat(f[0], 64)
	p, err2 := strconv.ParseFloat(f[1], 64)
	if err1 != nil || err2 != nil || p <= 0 {
		return 0
	}
	return q / p
}
