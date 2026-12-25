package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/llm"
)

// The same call about something that moves by itself waits longer each time
// and is refused later than one that can only give the same again.
func TestRepeatedCallsWaitAndStop(t *testing.T) {
	call := func(name, input string) llm.Part { return llm.Part{Name: name, Input: json.RawMessage(input)} }
	for _, c := range []struct {
		name  string
		waits []time.Duration // before the 1st, 2nd… time it is made
	}{
		{"get_infra", []time.Duration{0, 0, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}},
		{"get_workflow", []time.Duration{0, 0, 0}},
	} {
		var r repeats
		same := call(c.name, `{"name":"shop"}`)
		for i, want := range c.waits {
			wait, refused := r.before(same)
			if refused != "" || wait != want {
				t.Errorf("%s, time %d: waits %s, want %s; refused %q", c.name, i+1, wait, want, refused)
			}
			out := r.note(same, llm.Part{Content: "starting"})
			if told := strings.Contains(out, "Doing it again changes nothing"); told != (i > 0) {
				t.Errorf("%s, time %d: %q", c.name, i+1, out)
			}
		}
		if _, refused := r.before(same); !strings.Contains(refused, "Not run") {
			t.Errorf("%s was made again after %d equal results", c.name, len(c.waits))
		}
		if wait, refused := r.before(call(c.name, `{"name":"blog"}`)); wait != 0 || refused != "" {
			t.Errorf("%s with other arguments: %s %q", c.name, wait, refused)
		}
		// A change makes every call worth making again; reading does not.
		r.note(call("list_tables", `{}`), llm.Part{Content: "[]"})
		if _, refused := r.before(same); refused == "" {
			t.Errorf("%s was let through because something else was read", c.name)
		}
		r.note(call("create_infra", `{"kind":"container"}`), llm.Part{Content: "made"})
		if wait, refused := r.before(same); wait != 0 || refused != "" {
			t.Errorf("%s after a change: %s %q", c.name, wait, refused)
		}
	}
	// Another result starts the count again.
	var r repeats
	moving := call("get_infra", `{"name":"shop"}`)
	for _, out := range []string{"starting", "starting", "starting", "running"} {
		r.note(moving, llm.Part{Content: out})
	}
	if wait, refused := r.before(moving); wait != 0 || refused != "" {
		t.Errorf("after another result: %s %q", wait, refused)
	}
}

// A turn that is stopped does not sit out a wait.
func TestPauseEndsWithTheTurn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	began := time.Now()
	pause(ctx, time.Minute)
	pause(context.Background(), 0)
	pause(context.Background(), time.Millisecond)
	if d := time.Since(began); d > 5*time.Second {
		t.Errorf("waited %s", d)
	}
}
