package container

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"capivaraflow/internal/container/signals"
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
	if n.paused(c) {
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
	v := "0"
	if on {
		v = "1"
	}
	if err := os.WriteFile(filepath.Join(dir, "cgroup.freeze"), []byte(v), 0o644); err != nil {
		return fmt.Errorf("freeze: %w", err)
	}
	n.mu.Lock()
	if c.State == "running" || c.State == StatePaused {
		c.State = "running"
		if on {
			c.State = StatePaused
		}
	}
	n.mu.Unlock()
	n.save(c)
	return nil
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
