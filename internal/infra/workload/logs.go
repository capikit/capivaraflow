package workload

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
)

// What programs write, for whoever watches: the copies of a container and
// the runs of a job, as text for people or one JSON object per line for the
// screens.

// LogLine is one line of a copy's output.
type LogLine struct {
	Copy   string    `json:"copy,omitempty"`
	Time   time.Time `json:"time,omitzero"`
	Stream string    `json:"stream,omitempty"`
	Text   string    `json:"text"`
}

// LogView is which lines are asked for, and how they go out.
type LogView struct {
	Which  string // a container's copy (empty: all of them) or a job's run (empty: the last)
	Tail   int    // how many of the last lines
	Follow bool   // go on with what comes next
	JSON   bool   // each line is a LogLine in JSON, not text
}

// lineWriter sends lines out as they were asked for.
type lineWriter struct {
	bw    *bufio.Writer
	json  bool
	flush func()
}

func newLineWriter(w io.Writer, v LogView, flush func()) *lineWriter {
	return &lineWriter{bw: bufio.NewWriter(w), json: v.JSON, flush: flush}
}

func (w *lineWriter) line(l LogLine) {
	switch {
	case w.json:
		b, _ := json.Marshal(l)
		_, _ = w.bw.Write(append(b, '\n'))
	case l.Copy != "":
		fmt.Fprintf(w.bw, "%s | %s\n", l.Copy, l.Text)
	default:
		fmt.Fprintln(w.bw, l.Text)
	}
}

func (w *lineWriter) send() {
	_ = w.bw.Flush()
	w.flush()
}

// again waits for the next look at a log; false when whoever watched left.
func again(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(time.Second):
		return true
	}
}

// FollowLogs writes the last lines of a container's copies to w, each with
// the name of its copy, and with follow what comes after them until ctx ends.
func (m *Desk) FollowLogs(ctx context.Context, ws, name string, v LogView, w io.Writer, flush func()) error {
	s, err := m.workload(ctx, ws, name)
	if err != nil {
		return err
	}
	lines, err := m.WorkloadLogs(ctx, s, v.Which, v.Tail)
	if err != nil {
		return err
	}
	out := newLineWriter(w, v, flush)
	last := time.Time{}
	seen := map[string]bool{}
	emit := func(l LogLine) {
		key := l.Copy + l.Time.String() + l.Text
		if seen[key] {
			return
		}
		seen[key] = true
		out.line(l)
		if l.Time.After(last) {
			last = l.Time
		}
	}
	for _, l := range lines {
		emit(l)
	}
	out.send()
	for v.Follow && again(ctx) {
		lines, err := m.WorkloadLogs(ctx, s, v.Which, 500)
		if err != nil {
			return err
		}
		if len(seen) > 20000 {
			seen = map[string]bool{}
		}
		for _, l := range lines {
			if !l.Time.Before(last) {
				emit(l)
			}
		}
		out.send()
	}
	return nil
}

// pickRun finds a run of a job by its id, or by the start of it when only
// one run has it; which empty is the last one.
func (m *Desk) pickRun(ctx context.Context, j domain.Job, which string) (domain.JobRun, error) {
	limit := 200
	if which == "" {
		limit = 1
	}
	runs, err := m.store.JobRuns(ctx, j.ID, limit) // each comes with all it wrote
	if err != nil {
		return domain.JobRun{}, err
	}
	var picked []domain.JobRun
	for _, r := range runs {
		if which == "" || r.ID == which {
			return r, nil
		}
		if strings.HasPrefix(r.ID, which) {
			picked = append(picked, r)
		}
	}
	switch {
	case len(picked) == 1:
		return picked[0], nil
	case len(picked) > 1:
		return domain.JobRun{}, domain.Invalid("run", fmt.Sprintf("%d runs start with %q: give more of the id", len(picked), which))
	case which != "":
		return domain.JobRun{}, fmt.Errorf("%w: job %s has no run %q", domain.ErrNotFound, j.Name, which)
	}
	return domain.JobRun{}, fmt.Errorf("%w: job %s has not run yet", domain.ErrNotFound, j.Name)
}

// runLines are the lines of a run: what its container has while it goes on,
// what was kept of it afterwards.
func (m *Desk) runLines(ctx context.Context, r domain.JobRun) []LogLine {
	var out []LogLine
	if r.Status == "running" {
		if m.jobs != nil {
			for _, l := range m.jobs.Lines(ctx, r.ID) {
				out = append(out, LogLine{Time: l.Time, Stream: l.Stream, Text: l.Text})
			}
		}
		return out
	}
	if r.Output == "" {
		return nil
	}
	for text := range strings.SplitSeq(strings.TrimSuffix(r.Output, "\n"), "\n") {
		out = append(out, LogLine{Text: text})
	}
	return out
}

func lastLines(list []LogLine, n int) []LogLine {
	if n > 0 && len(list) > n {
		return list[len(list)-n:]
	}
	return list
}

// after are the lines of now that were not among those of before: a log is
// read again from its end, and its first lines may be gone meanwhile.
func after(before, now []LogLine) []LogLine {
	for gone := range before {
		kept := before[gone:]
		if len(kept) > len(now) {
			continue
		}
		same := true
		for i := range kept {
			if kept[i].Text != now[i].Text {
				same = false
				break
			}
		}
		if same {
			return now[len(kept):]
		}
	}
	return now
}

// FollowRun writes the output of a job's run to w: what was kept of one that
// ended; of one still going what it wrote so far and, with follow, the rest
// until it ends.
func (m *Desk) FollowRun(ctx context.Context, ws, name string, v LogView, w io.Writer, flush func()) error {
	j, err := m.store.Job(ctx, ws, name)
	if err != nil {
		return err
	}
	run, err := m.pickRun(ctx, j, v.Which)
	if err != nil {
		return err
	}
	out := newLineWriter(w, v, flush)
	before := m.runLines(ctx, run)
	for _, l := range lastLines(before, v.Tail) {
		out.line(l)
	}
	out.send()
	for v.Follow && run.Status == "running" && again(ctx) {
		if run, err = m.store.JobRun(ctx, j.ID, run.ID); err != nil {
			return err
		}
		now := m.runLines(ctx, run)
		if run.Status == "running" && len(now) == 0 {
			continue // its container is not there yet, or not any more
		}
		if len(now) > 0 && strings.HasPrefix(now[0].Text, "…") {
			now = now[1:] // kept from the middle of a line
		}
		for _, l := range after(before, now) {
			out.line(l)
		}
		before = now
		out.send()
	}
	return nil
}

// runOutput is the action's answer: a run's output in one text.
func (m *Desk) runOutput(ctx context.Context, j domain.Job, args map[string]any) (any, error) {
	r, err := m.pickRun(ctx, j, desk.ArgString(args, "run"))
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	for _, l := range lastLines(m.runLines(ctx, r), desk.ArgInt(args, "tail")) {
		b.WriteString(l.Text + "\n")
	}
	return map[string]any{"run": r.ID, "status": r.Status, "output": b.String()}, nil
}
