package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"capivaraflow/internal/llm"
)

// maxSame is how many times a call may give the same result in one message
// before it is no longer made; maxSameLive is that of a call about something
// that moves by itself (a container that is starting).
const (
	maxSame     = 3
	maxSameLive = 6
)

// maxStuck is how many answers in a row may hold nothing but such calls
// before the turn ends.
const maxStuck = 3

// repeats counts the calls of one message that gave what they had given
// before: a model that repeats one is told so, then refused, instead of
// going round until the step limit.
type repeats struct {
	mu   sync.Mutex
	last map[string]*lastResult
}

type lastResult struct {
	out string
	n   int
}

func callKey(c llm.Part) string { return c.Name + "\x00" + string(c.Input) }

// liveTools read what changes without the assistant doing anything.
var liveTools = map[string]bool{"list_infra": true, "get_infra": true, "infra_overview": true, "infra_events": true, "infra_action": true,
	"list_containers": true, "container_logs": true, "list_executions": true, "get_execution": true, "query_table": true, "fetch_url": true}

// readTools change nothing.
func readTool(name string) bool {
	for _, p := range []string{"get_", "list_", "search_", "query_", "fetch_", "diff_", "infra_kinds", "infra_overview", "infra_events", "app_guide", "product_docs", "container_logs"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// before says how long to wait before a call is made again, and why it is
// not made at all.
func (r *repeats) before(c llm.Part) (wait time.Duration, refused string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	was := r.last[callKey(c)]
	if was == nil {
		return 0, ""
	}
	limit := maxSame
	if liveTools[c.Name] {
		if limit = maxSameLive; was.n > 1 { // 2, 4, 8, 16 seconds: a wait that is of use
			wait = repeatWait << (was.n - 1)
		}
	}
	if was.n >= limit {
		return 0, fmt.Sprintf("Not run: this exact call already gave this exact result %d times in this message, and nothing changed since. Its result is above. Do something else, or stop and tell the user what blocks you.", was.n)
	}
	return wait, ""
}

// repeatWait is half of the first wait.
var repeatWait = time.Second

// note keeps a call's result and says so on one it had given before. Once
// something was changed, every call may give something new: they start again.
func (r *repeats) note(c llm.Part, res llm.Part) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := callKey(c)
	was := r.last[key]
	if was != nil && was.out == res.Content {
		was.n++
		return res.Content + fmt.Sprintf("\n\n(Note: you have now made exactly this call and got exactly this result %d times in this message. Doing it again changes nothing: try something else, or stop and tell the user what blocks you.)", was.n)
	}
	if r.last == nil || !readTool(c.Name) && !res.IsError {
		r.last = map[string]*lastResult{}
	}
	r.last[key] = &lastResult{out: res.Content, n: 1}
	return res.Content
}

// pause waits, unless the turn is stopped first.
func pause(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
