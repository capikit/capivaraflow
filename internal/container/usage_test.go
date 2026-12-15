package container

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func TestCPUPercent(t *testing.T) {
	cases := []struct {
		prev, cur uint64
		elapsed   time.Duration
		want      float64
	}{
		{0, 500_000, time.Second, 50},            // half a core
		{1_000_000, 3_000_000, time.Second, 200}, // two cores
		{0, 0, time.Second, 0},
		{5, 1, time.Second, 0}, // counter reset (restart)
		{0, 100, 0, 0},         // no time passed
		{0, 250_000, 500 * time.Millisecond, 50},
	}
	for _, c := range cases {
		if got := CPUPercent(c.prev, c.cur, c.elapsed); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("CPUPercent(%d, %d, %v) = %v, want %v", c.prev, c.cur, c.elapsed, got, c.want)
		}
	}
}

func TestSamplerMeasure(t *testing.T) {
	var s usageSampler
	// A container burning one core: the counter follows the wall clock.
	start := time.Now().Add(-10 * time.Second)
	read := func(id string) (rawUsage, bool) {
		if id == "gone" {
			return rawUsage{}, false
		}
		return rawUsage{cpuUsec: uint64(time.Since(start).Microseconds()), memory: 42 << 20, memLimit: 128 << 20}, true
	}
	out := s.measure(context.Background(), []string{"a", "gone"}, map[string]string{"a": "web-1"}, read)
	if len(out) != 1 || out[0].ID != "a" || out[0].Name != "web-1" {
		t.Fatalf("measure = %+v", out)
	}
	if out[0].CPUPercent < 80 || out[0].CPUPercent > 120 {
		t.Errorf("cpu = %v, want about 100", out[0].CPUPercent)
	}
	if out[0].MemoryBytes != 42<<20 || out[0].MemoryLimitBytes != 128<<20 {
		t.Errorf("memory = %+v", out[0])
	}
	// A kept sample younger than sampleMinAge forces a second reading;
	// an old enough one is used as is (no wait).
	s.mu.Lock()
	s.last["a"] = cpuSample{time.Now().Add(-time.Second), uint64(time.Since(start).Microseconds()) - 1_000_000}
	s.mu.Unlock()
	t0 := time.Now()
	out = s.measure(context.Background(), []string{"a"}, nil, read)
	if time.Since(t0) >= sampleWait {
		t.Error("a recent kept sample should not wait for a second reading")
	}
	if len(out) != 1 || out[0].CPUPercent < 80 || out[0].CPUPercent > 120 {
		t.Errorf("measure with kept sample = %+v", out)
	}
}

func TestParseCgroupFiles(t *testing.T) {
	stat := parseFlatKeyed(strings.NewReader("usage_usec 1234\nuser_usec 1000\nbad line here\n"))
	if stat["usage_usec"] != 1234 || stat["user_usec"] != 1000 {
		t.Errorf("parseFlatKeyed = %v", stat)
	}
	if got := workingSet(100, map[string]uint64{"inactive_file": 30}); got != 70 {
		t.Errorf("workingSet = %d", got)
	}
	if got := workingSet(10, map[string]uint64{"inactive_file": 30}); got != 0 {
		t.Errorf("workingSet below zero = %d", got)
	}
	if got := parseCPUMax("150000 100000\n"); got != 1.5 {
		t.Errorf("parseCPUMax = %v", got)
	}
	if got := parseCPUMax("max 100000\n"); got != 0 {
		t.Errorf("parseCPUMax(max) = %v", got)
	}
}

func TestImageGCThresholds(t *testing.T) {
	d := DiskStat{Used: 86, Avail: 14} // 86% full
	if !d.AboveHigh(85) {
		t.Error("86% should start a collection at 85%")
	}
	if d.AboveHigh(90) || d.AboveHigh(0) {
		t.Error("below the high threshold, or with collection off, nothing starts")
	}
	if d.BelowLow(80) {
		t.Error("86% is not below 80%")
	}
	if !(DiskStat{Used: 79, Avail: 21}).BelowLow(80) {
		t.Error("79% is below 80%")
	}
	if (DiskStat{}).UsedPercent() != 0 {
		t.Error("an empty stat is 0%")
	}
}

func TestImageGCOrderAndProtection(t *testing.T) {
	now := time.Now()
	imgs := []ImageCandidate{
		{ID: "new", LastUsed: now.Add(-time.Minute)},
		{ID: "old", LastUsed: now.Add(-72 * time.Hour)},
		{ID: "app", LastUsed: now.Add(-96 * time.Hour)},  // an application references it
		{ID: "ctr", LastUsed: now.Add(-100 * time.Hour)}, // a container uses it
		{ID: "mid", LastUsed: now.Add(-24 * time.Hour)},
	}
	protected := func(id string) bool { return id == "app" || id == "ctr" }
	got := gcOrder(imgs, protected, now, 10*time.Minute)
	var ids []string
	for _, im := range got {
		ids = append(ids, im.ID)
	}
	if strings.Join(ids, ",") != "old,mid" {
		t.Fatalf("gcOrder = %v, want old,mid (least recently used first, protected and recent left out)", ids)
	}
	// Without a minimum age the new one goes too, last.
	if got := gcOrder(imgs, protected, now, 0); len(got) != 3 || got[2].ID != "new" {
		t.Errorf("gcOrder without min age = %+v", got)
	}

	// collect stops once the disk is below the low threshold and skips
	// images that fail to go.
	used := 90
	removedIDs := []string{}
	res := collect([]ImageCandidate{{ID: "a"}, {ID: "busy"}, {ID: "b"}, {ID: "c"}},
		func() bool { return used >= 80 },
		func(im ImageCandidate) error {
			if im.ID == "busy" {
				return errors.New("in use")
			}
			removedIDs = append(removedIDs, im.ID)
			used -= 6
			return nil
		})
	if len(res) != 2 || strings.Join(removedIDs, ",") != "a,b" {
		t.Errorf("collect removed %v (%d), want a,b", removedIDs, len(res))
	}
}
