package container

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"capivaraflow/internal/signals"
)

var _ Controller = (*Native)(nil)

// running is a container that runs (or is paused) and its init's pid.
func (n *Native) running(id string) (*native, int, error) {
	c, err := n.find(id)
	if err != nil {
		return nil, 0, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if (c.State != "running" && c.State != StatePaused) || c.Pid == 0 {
		return nil, 0, ErrNotRunning
	}
	return c, c.Pid, nil
}

// Signal sends a signal to init, which passes it to the workload. SIGKILL
// ends the whole container; SIGSTOP and SIGCONT are pause and resume.
func (n *Native) Signal(ctx context.Context, id, sig string) error {
	c, pid, err := n.running(id)
	if err != nil {
		return err
	}
	s, err := signals.Parse(sig)
	if err != nil {
		return err
	}
	switch s {
	case syscall.SIGSTOP, syscall.SIGCONT, syscall.SIGTSTP:
		return fmt.Errorf("%s: pause and resume the container instead", signals.Name(s))
	case syscall.SIGKILL:
		return n.kill(c, 0)
	}
	n.mu.Lock()
	paused := c.State == StatePaused
	n.mu.Unlock()
	if paused {
		return errors.New("the container is paused: resume it first")
	}
	return syscall.Kill(pid, s)
}

// Pause freezes the container's group: every process stops where it is
// until Resume (cgroup v2 freezer).
func (n *Native) Pause(ctx context.Context, id string) error { return n.freeze(id, true) }

// Resume thaws a paused container.
func (n *Native) Resume(ctx context.Context, id string) error { return n.freeze(id, false) }

func (n *Native) freeze(id string, on bool) error {
	c, _, err := n.running(id)
	if err != nil {
		return err
	}
	dir, err := n.groupOf(c)
	if err != nil {
		return err
	}
	n.mu.Lock()
	if !c.held { // else it is done when the copy of its volume lets it go
		err = setFrozen(dir, on)
	}
	if err == nil && (c.State == "running" || c.State == StatePaused) {
		c.State = "running"
		if on {
			c.State = StatePaused
		}
	}
	n.mu.Unlock()
	if err != nil {
		return err
	}
	n.save(c)
	return nil
}

func setFrozen(dir string, on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	if err := os.WriteFile(filepath.Join(dir, "cgroup.freeze"), []byte(v), 0o644); err != nil {
		return fmt.Errorf("freeze: %w", err)
	}
	return nil
}

// hold makes the containers that write to a volume stand still while it is
// copied, and returns what lets them go on. It is not a pause: nobody asked for
// it, so their state does not change. No program starts meanwhile. When one
// cannot be held, none is, and the log says so.
func (n *Native) hold(volume string) (release func()) {
	n.copying.Lock()
	held := map[*native]string{} // to its group
	letGo := func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		for c, dir := range held {
			c.held, c.heldUntil = false, time.Now()
			_ = setFrozen(dir, c.State == StatePaused) // gone, when it ended meanwhile
		}
		clear(held)
	}
	n.mu.Lock()
	var err error
	for _, c := range n.ctrs {
		if (c.State != "running" && c.State != StatePaused) || !slices.Contains(n.writes(c.Spec), volume) {
			continue
		}
		var dir string
		if dir, err = n.groupOf(c); err == nil {
			c.held, held[c] = true, dir
			err = setFrozen(dir, true)
		}
		if err != nil {
			err = fmt.Errorf("container %s: %w", c.Name, err)
			break
		}
	}
	n.mu.Unlock()
	for c, dir := range held {
		if err == nil && !standsStill(dir) {
			err = fmt.Errorf("container %s: its programs did not stand still", c.Name)
		}
	}
	if err != nil {
		letGo()
		n.log.Warn("a volume is copied while programs may write to it: what a database keeps there may not add up in this copy", "volume", volume, "err", err)
	}
	return func() {
		letGo()
		n.copying.Unlock()
	}
}

// standsStill waits until every process of a group told to freeze has stopped,
// or the group has ended.
func standsStill(dir string) bool {
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		b, err := os.ReadFile(filepath.Join(dir, "cgroup.events"))
		if err != nil || strings.Contains(string(b), "frozen 1") {
			return true
		}
	}
	return false
}

// HeldSince tells whether a container stood still for a copy of its volume at
// any moment since t: a check that failed meanwhile says nothing about it.
func (n *Native) HeldSince(id string, t time.Time) bool {
	c, err := n.find(id)
	if err != nil {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return c.held || c.heldUntil.After(t)
}

// SetLimits writes new memory and CPU limits into the running container's
// group and keeps them with it.
func (n *Native) SetLimits(ctx context.Context, id string, memoryMB int64, cpus float64) error {
	c, _, err := n.running(id)
	if err != nil {
		return err
	}
	dir, err := n.groupOf(c)
	if err != nil {
		return err
	}
	if memoryMB < 0 || cpus < 0 {
		return errors.New("limits are 0 (none) or more")
	}
	mem, cpu := n.cg.memoryMax(memoryMB), "max 100000"
	if cpus > 0 {
		cpu = fmt.Sprintf("%d 100000", int64(cpus*100000))
	}
	if err := os.WriteFile(filepath.Join(dir, "memory.max"), []byte(mem), 0o644); err != nil {
		return fmt.Errorf("memory limit: %w", err)
	}
	// Not every kernel counts swap.
	if err := os.WriteFile(filepath.Join(dir, "memory.swap.max"), []byte(n.cg.swapMax(memoryMB)), 0o644); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("swap limit: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cpu.max"), []byte(cpu), 0o644); err != nil {
		return fmt.Errorf("CPU limit: %w", err)
	}
	n.mu.Lock()
	c.Spec.MemoryMB, c.Spec.CPUs = memoryMB, cpus
	n.mu.Unlock()
	n.save(c)
	return nil
}

// groupOf is the container's cgroup, when this server has them.
func (n *Native) groupOf(c *native) (string, error) {
	if n.cg.base == "" || len(c.ID) < 12 {
		return "", errors.New("this server does not give containers their own cgroup, so they cannot be paused or have limits changed (" + n.cg.note + ")")
	}
	dir := filepath.Join(n.cg.base, "c-"+c.ID[:12])
	if _, err := os.Stat(dir); err != nil {
		return "", fmt.Errorf("the container's cgroup is gone: %w", err)
	}
	return dir, nil
}

// paused reads whether the container's group is frozen.
func (n *Native) paused(c *native) bool {
	dir, err := n.groupOf(c)
	if err != nil {
		return false
	}
	b, err := os.ReadFile(filepath.Join(dir, "cgroup.freeze"))
	return err == nil && strings.TrimSpace(string(b)) == "1"
}
