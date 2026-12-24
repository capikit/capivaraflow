package container

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// One application that takes all it can reaches its own limits; the one
// beside it and the server go on as before. It needs a cgroup of its own:
// make limits.
func TestLimitsHoldEachApplication(t *testing.T) {
	n := engine(t)
	if n.cg.base == "" {
		skipOrFail(t, "limits", n.cg.note)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	run := func(t *testing.T, s Spec) string {
		t.Helper()
		s.Image, s.Cmd = "test/app:1", append([]string{"/bin/app"}, s.Cmd...)
		info, err := n.Run(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = n.Remove(context.Background(), info.ID, true) })
		return info.ID
	}
	beside := run(t, Spec{Cmd: []string{"serve", "8080"}, MemoryMB: 64})
	answers := func(t *testing.T) {
		t.Helper()
		var out bytes.Buffer
		began := time.Now()
		code, err := n.Exec(ctx, beside, ExecSpec{Cmd: []string{"/bin/app", "get", "127.0.0.1:8080"}, Stdout: &out})
		if err != nil || code != 0 || !strings.Contains(out.String(), "hello from") {
			t.Errorf("the one beside: %d %v %q", code, err, out.String())
		}
		if took := time.Since(began); took > 5*time.Second {
			t.Errorf("the one beside took %s to answer", took)
		}
		if got, _ := n.Inspect(ctx, beside); got.State != "running" {
			t.Errorf("the one beside is %s", got.State)
		}
	}
	answers(t)

	t.Run("memory", func(t *testing.T) {
		id := run(t, Spec{Cmd: []string{"eat", "256"}, MemoryMB: 64})
		if code, err := n.Wait(ctx, id); err != nil || code != 137 {
			t.Errorf("256 MB in 64: exit code %d %v, want 137 (killed)", code, err)
		}
		answers(t)
	})
	t.Run("the server's default memory", func(t *testing.T) {
		n.SetDefaultMemory(64)
		defer n.SetDefaultMemory(0)
		id := run(t, Spec{Cmd: []string{"eat", "256"}})
		if code, err := n.Wait(ctx, id); err != nil || code == 0 {
			t.Errorf("256 MB in a default of 64: exit code %d %v", code, err)
		}
		answers(t)
	})
	t.Run("CPU", func(t *testing.T) {
		id := run(t, Spec{Cmd: []string{"burn"}, CPUs: 0.5})
		waitReady(t, n, id)
		first, ok := n.cg.read(id)
		began := time.Now()
		answers(t)
		time.Sleep(2 * time.Second)
		last, _ := n.cg.read(id)
		used := float64(last.cpuUsec-first.cpuUsec) / float64(time.Since(began).Microseconds())
		if !ok || used > 0.7 || used < 0.1 {
			t.Errorf("it used %.2f CPUs of 0.5", used)
		}
		answers(t)
	})
	t.Run("processes", func(t *testing.T) {
		id := run(t, Spec{Cmd: []string{"spawn", "200"}, Pids: 60})
		waitReady(t, n, id)
		lines, _ := n.Logs(ctx, id, 0)
		made := -1
		for _, l := range lines {
			_, _ = fmt.Sscanf(l.Text, "started %d", &made)
		}
		if made < 0 || made >= 60 {
			t.Errorf("it started %d processes of 60 allowed", made)
		}
		answers(t)
	})
}
