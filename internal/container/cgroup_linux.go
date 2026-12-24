package container

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// cgroups places containers in cgroup v2 groups for memory, CPU and process
// limits. It needs a cgroup delegated to capivaraflow (a systemd service with
// Delegate=yes). capivaraflow first moves itself to a "capivaraflow" leaf so its own
// group may hold children; it only does that when it is alone in the group,
// so it never moves processes that are not its own.
type cgroups struct {
	base string // where container groups go; "" when limits are off
	note string
	// defaultMemMB is what a container without a memory limit may use
	// (0: all of it); see default_memory.go.
	defaultMemMB int64
	log          *slog.Logger
}

const cgroupRoot = "/sys/fs/cgroup"

// newCgroups finds capivaraflow's cgroup. The fixed notes it sets are shown on the
// Infrastructure page, which translates them by their text (lib/i18n/dict.ts):
// change one there too.
func newCgroups(log *slog.Logger) *cgroups {
	cg := &cgroups{log: log}
	raw, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		cg.note = "cgroups unavailable"
		return cg
	}
	var rel string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "0::") {
			rel = strings.TrimPrefix(line, "0::")
		}
	}
	if rel == "" {
		cg.note = "cgroup v2 is not in use, so memory and CPU limits are not enforced"
		return cg
	}
	self := filepath.Join(cgroupRoot, rel)
	if filepath.Base(self) == "capivaraflow" { // already moved (restart in the same group)
		self = filepath.Dir(self)
	}
	if syscall.Access(self, 2 /* W_OK */) != nil {
		cg.note = "capivaraflow's cgroup is not delegated to it, so memory and CPU limits are not enforced (run it as a systemd service with Delegate=yes)"
		return cg
	}
	procs, _ := os.ReadFile(filepath.Join(self, "cgroup.procs"))
	others := 0
	for _, p := range strings.Fields(string(procs)) {
		if p != strconv.Itoa(os.Getpid()) {
			others++
		}
	}
	if others > 0 {
		cg.note = "capivaraflow shares its cgroup with other programs, so memory and CPU limits are not enforced (run it as a systemd service with Delegate=yes)"
		return cg
	}
	leaf := filepath.Join(self, "capivaraflow")
	if err := os.MkdirAll(leaf, 0o755); err == nil && len(strings.Fields(string(procs))) > 0 {
		if err := os.WriteFile(filepath.Join(leaf, "cgroup.procs"), []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
			cg.note = "could not prepare cgroups: " + err.Error()
			return cg
		}
	}
	available, _ := os.ReadFile(filepath.Join(self, "cgroup.controllers"))
	for _, c := range []string{"memory", "cpu", "pids"} {
		if slices.Contains(strings.Fields(string(available)), c) {
			_ = os.WriteFile(filepath.Join(self, "cgroup.subtree_control"), []byte("+"+c), 0o644)
		}
	}
	enabled, _ := os.ReadFile(filepath.Join(self, "cgroup.subtree_control"))
	if !strings.Contains(string(enabled), "memory") {
		cg.note = "the memory controller is not delegated to capivaraflow, so limits are not enforced"
		return cg
	}
	if !strings.Contains(string(enabled), "cpu") {
		cg.note = "the CPU controller is not delegated to capivaraflow; memory limits are enforced, CPU limits are not"
	}
	cg.base = self
	return cg
}

// place moves a container's init into its own group with the spec's limits.
func (cg *cgroups) place(id string, pid int, s Spec) bool {
	if cg.base == "" {
		return false
	}
	dir := filepath.Join(cg.base, "c-"+id[:12])
	if err := os.Mkdir(dir, 0o755); err != nil && !os.IsExist(err) {
		cg.log.Warn("cgroup", "error", err)
		return false
	}
	cg.limit(dir, s)
	if err := os.WriteFile(filepath.Join(dir, "cgroup.procs"), []byte(strconv.Itoa(pid)), 0o644); err != nil {
		cg.log.Warn("cgroup placement", "error", err)
		_ = os.Remove(dir)
		return false
	}
	return true
}

// restore puts the limits back on the group of a container that kept running
// while capivaraflow restarted. systemd starts the new capivaraflow in the
// service's own group, and to do that it switches the controllers of that
// group's children off: the groups stay, but their limits are gone (memory.max
// reads "max" again). newCgroups switches the controllers back on; this writes
// the limits again. Memory the container used before is no longer counted in
// its group, only what it uses from now on.
func (cg *cgroups) restore(id string, pid int, s Spec) bool {
	if cg.base == "" || len(id) < 12 {
		return false
	}
	dir := filepath.Join(cg.base, "c-"+id[:12])
	if _, err := os.Stat(dir); err != nil {
		return cg.place(id, pid, s)
	}
	cg.limit(dir, s)
	return true
}

// limit writes a spec's memory, CPU and process limits into a group.
func (cg *cgroups) limit(dir string, s Spec) {
	write := func(file, v string) {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(v), 0o644); err != nil && !os.IsNotExist(err) {
			cg.log.Debug("cgroup limit", "file", file, "error", err)
		}
	}
	write("memory.max", cg.memoryMax(s.MemoryMB))
	write("memory.swap.max", cg.swapMax(s.MemoryMB))
	if s.CPUs > 0 {
		write("cpu.max", fmt.Sprintf("%d 100000", int64(s.CPUs*100000)))
	}
	pids := s.Pids
	if pids <= 0 {
		pids = 4096
	}
	write("pids.max", strconv.FormatInt(pids, 10))
}

// memoryMax is what goes into memory.max for a limit in MB: the limit, the
// server's default when there is none, or "max".
func (cg *cgroups) memoryMax(memoryMB int64) string {
	if memoryMB <= 0 {
		memoryMB = cg.defaultMemMB
	}
	if memoryMB <= 0 {
		return "max"
	}
	return strconv.FormatInt(memoryMB<<20, 10)
}

// swapMax is what goes into memory.swap.max: none for a container with a
// limit of its own, which is a promise of memory; as much again as the
// server's default for one that lives by it, so it cannot fill the swap the
// others need; "max" when there is no limit at all.
func (cg *cgroups) swapMax(memoryMB int64) string {
	if memoryMB > 0 {
		return "0"
	}
	return cg.memoryMax(0)
}

// outOfMemory reports whether the kernel ended a process of a container's
// group for reaching its memory limit.
func (cg *cgroups) outOfMemory(id string) bool {
	if cg.base == "" || len(id) < 12 {
		return false
	}
	f, err := os.Open(filepath.Join(cg.base, "c-"+id[:12], "memory.events"))
	if err != nil {
		return false
	}
	defer f.Close()
	return parseFlatKeyed(f)["oom_kill"] > 0
}

func (cg *cgroups) remove(id string) {
	if cg.base == "" || len(id) < 12 {
		return
	}
	_ = os.Remove(filepath.Join(cg.base, "c-"+id[:12]))
}

// read takes a reading of a container's group: cpu.stat usage_usec,
// memory.current minus the inactive file cache, and the limits set on it.
func (cg *cgroups) read(id string) (rawUsage, bool) {
	if cg.base == "" || len(id) < 12 {
		return rawUsage{}, false
	}
	dir := filepath.Join(cg.base, "c-"+id[:12])
	f, err := os.Open(filepath.Join(dir, "cpu.stat"))
	if err != nil {
		return rawUsage{}, false
	}
	cpu := parseFlatKeyed(f)
	f.Close()
	usec, ok := cpu["usage_usec"]
	if !ok {
		return rawUsage{}, false
	}
	raw := rawUsage{cpuUsec: usec}
	if b, err := os.ReadFile(filepath.Join(dir, "memory.current")); err == nil {
		cur, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		var stat map[string]uint64
		if f, err := os.Open(filepath.Join(dir, "memory.stat")); err == nil {
			stat = parseFlatKeyed(f)
			f.Close()
		}
		raw.memory = workingSet(cur, stat)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "memory.max")); err == nil {
		raw.memLimit, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64) // "max": 0
	}
	if b, err := os.ReadFile(filepath.Join(dir, "cpu.max")); err == nil {
		raw.cpuLimit = parseCPUMax(string(b))
	}
	return raw, true
}
