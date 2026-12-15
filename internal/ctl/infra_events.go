package ctl

// Event history from the terminal: `llmflow infra events` (the workspace's,
// optionally followed with --watch) and `describe` for applications and
// jobs (definition, state and recent events in one screen).

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"llmflow/internal/domain"
)

// eventCommands adds the event commands to `llmflow infra` and its groups.
func eventCommands(cmds []*cobra.Command) []*cobra.Command {
	for _, c := range cmds {
		switch c.Name() {
		case "apps":
			c.AddCommand(appDescribeCmd())
		case "jobs":
			c.AddCommand(jobDescribeCmd())
		}
	}
	return append(cmds, eventsCmd())
}

func (c *Client) events(ctx context.Context, path string, q url.Values) ([]domain.InfraEvent, error) {
	var out []domain.InfraEvent
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	err := c.Do(ctx, "GET", c.ws(path), nil, &out)
	return out, err
}

// age is a short duration like kubectl's: 45s, 12m, 3h, 2d.
func age(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(int(d.Seconds()), 0))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// eventAge is "5m", or "2m (x7 over 1h)" for a merged event.
func eventAge(e domain.InfraEvent) string {
	if e.Count > 1 {
		return fmt.Sprintf("%s (x%d over %s)", age(e.LastSeen), e.Count, age(e.FirstSeen))
	}
	return age(e.LastSeen)
}

func typeWord(t string) string {
	if t == domain.EventWarning {
		return "Warning"
	}
	return "Normal"
}

// printEvents prints an object's events oldest first, as describe does.
func printEvents(list []domain.InfraEvent) {
	fmt.Println()
	fmt.Println("Events:")
	if len(list) == 0 {
		fmt.Println("  <none>")
		return
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].LastSeen.Before(list[j].LastSeen) })
	t := newTable()
	t.head("  TYPE", "REASON", "AGE", "MESSAGE")
	for _, e := range list {
		t.row("  "+typeWord(e.Type), e.Reason, eventAge(e), e.Message)
	}
	t.flush()
}

func eventsCmd() *cobra.Command {
	var output, kind string
	var warnings, watch bool
	var limit int
	cmd := &cobra.Command{
		Use:     "events",
		Aliases: []string{"event", "ev"},
		Short:   "Show what happened to applications, jobs and routes (starts, restarts, failed checks, rollouts, runs)",
		Long: `Lists the workspace's infrastructure events, most recent last. An event says
what llmflow did or noticed (a replica started, became ready or failed its
check, an image was pulled, a job run failed, a certificate was issued).
Repeated events are merged: COUNT says how many times it happened between
FIRST and LAST. Events are kept 3 days, at most 100 per object.

--watch keeps printing new and updated events until interrupted.`,
		Example: `  llmflow infra events
  llmflow infra events --warnings
  llmflow infra events --kind job -w`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			q := url.Values{}
			if kind != "" {
				q.Set("kind", strings.TrimSuffix(strings.ToLower(kind), "s"))
				if q.Get("kind") == "app" {
					q.Set("kind", domain.EventKindApplication)
				}
			}
			if warnings {
				q.Set("type", domain.EventWarning)
			}
			if limit > 0 {
				q.Set("limit", fmt.Sprint(limit))
			}
			list, err := c.events(cmd.Context(), "/infra/events", q)
			if err != nil {
				return err
			}
			sort.SliceStable(list, func(i, j int) bool { return list[i].LastSeen.Before(list[j].LastSeen) })
			if !watch {
				return render(output, list, func(t *table) {
					eventHead(t)
					for _, e := range list {
						eventRow(t, e)
					}
				})
			}
			return watchEvents(cmd.Context(), c, q, list)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	cmd.Flags().StringVar(&kind, "kind", "", "only application, job, route or image")
	cmd.Flags().BoolVar(&warnings, "warnings", false, "only warnings")
	cmd.Flags().BoolVarP(&watch, "watch", "w", false, "keep printing new events")
	cmd.Flags().IntVar(&limit, "limit", 0, "how many (default 100, at most 1000)")
	return cmd
}

func eventHead(t *table) { t.head("LAST", "TYPE", "REASON", "OBJECT", "COUNT", "MESSAGE") }

func eventRow(t *table, e domain.InfraEvent) {
	t.row(age(e.LastSeen), typeWord(e.Type), e.Reason, e.Kind+"/"+e.ObjectName, fmt.Sprint(e.Count), e.Message)
}

// watchEvents prints what is known, then polls for events seen since the
// last one printed (an event seen again comes back with its new count).
func watchEvents(ctx context.Context, c *Client, q url.Values, list []domain.InfraEvent) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	t := newTable()
	eventHead(t)
	var since time.Time
	for _, e := range list {
		eventRow(t, e)
		if e.LastSeen.After(since) {
			since = e.LastSeen
		}
	}
	t.flush()
	if since.IsZero() {
		since = time.Now().Add(-time.Second)
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * time.Second):
		}
		q.Set("since", since.UTC().Format(time.RFC3339Nano))
		more, err := c.events(ctx, "/infra/events", q)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		sort.SliceStable(more, func(i, j int) bool { return more[i].LastSeen.Before(more[j].LastSeen) })
		t := newTable()
		for _, e := range more {
			eventRow(t, e)
			if e.LastSeen.After(since) {
				since = e.LastSeen
			}
		}
		t.flush()
	}
}

func appDescribeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "describe NAME",
		Short: "Show an application's definition, state and recent events",
		Long: `Shows in one screen what the application is (image, copies, ports, checks,
restart policy, limits), how it runs now (each copy, its ports, the last
error) and its recent events, oldest first, to see why it is not ready.`,
		Example: `  llmflow infra apps describe web`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			s, err := c.service(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			evs, err := c.events(cmd.Context(), "/services/"+url.PathEscape(s.ID)+"/events", url.Values{"limit": {"30"}})
			if err != nil {
				return err
			}
			describeService(s)
			printEvents(evs)
			return nil
		},
	}
}

func describeService(s serviceView) {
	field := func(k, v string) { fmt.Printf("%-16s%s\n", k+":", v) }
	field("Name", s.Name)
	field("Image", s.Image)
	if s.Registry != "" {
		field("Registry", s.Registry)
	}
	if len(s.Command) > 0 {
		field("Command", strings.Join(s.Command, " "))
	}
	field("Replicas", fmt.Sprintf("%d desired, %s", s.Replicas, readiness(s)))
	field("Restart", s.Restart)
	field("Network", dash(s.Network))
	ports := make([]string, 0, len(s.Ports))
	for _, p := range s.Ports {
		pub := ""
		if p.Public {
			pub = " (public)"
		}
		ports = append(ports, fmt.Sprintf("%d->%d%s", p.Port, p.Target, pub))
	}
	field("Ports", dash(strings.Join(ports, ", ")))
	vols := make([]string, 0, len(s.Volumes))
	for _, v := range s.Volumes {
		vols = append(vols, v.Source+":"+v.Target)
	}
	field("Volumes", dash(strings.Join(vols, ", ")))
	startup, ready, live := s.Probes()
	field("Startup", probeText(startup))
	field("Readiness", probeText(ready))
	field("Liveness", probeText(live))
	limits := []string{}
	if s.MemoryMB > 0 {
		limits = append(limits, fmt.Sprintf("memory %d MB", s.MemoryMB))
	}
	if s.CPUs > 0 {
		limits = append(limits, fmt.Sprintf("cpus %g", s.CPUs))
	}
	field("Limits", dash(strings.Join(limits, ", ")))
	if names := s.Secrets(); len(names) > 0 {
		field("Connections", strings.Join(names, ", "))
	}
	field("Updated", ago(s.UpdatedAt))
	fmt.Println()
	printStatus(s)
}

func probeText(p *domain.Probe) string {
	if p == nil {
		return "-"
	}
	what := p.Type
	switch p.Type {
	case "http":
		what = fmt.Sprintf("http GET :%d%s", p.Port, p.Path)
	case "tcp":
		what = fmt.Sprintf("tcp :%d", p.Port)
	case "exec":
		what = "exec " + strings.Join(p.Command, " ")
	}
	return fmt.Sprintf("%s every %ds, timeout %ds, %d failures", what, p.Period(), p.Timeout(), p.Failures())
}

func jobDescribeCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "describe NAME",
		Short:   "Show a job's definition, recent runs and events",
		Example: `  llmflow infra jobs describe backup`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			j, _, err := c.job(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			runs, err := c.jobRuns(cmd.Context(), j.ID)
			if err != nil {
				return err
			}
			evs, err := c.events(cmd.Context(), "/jobs/"+url.PathEscape(j.ID)+"/events", url.Values{"limit": {"30"}})
			if err != nil {
				return err
			}
			field := func(k, v string) { fmt.Printf("%-16s%s\n", k+":", v) }
			field("Name", j.Name)
			field("Image", j.Image)
			if j.Registry != "" {
				field("Registry", j.Registry)
			}
			if len(j.Command) > 0 {
				field("Command", strings.Join(j.Command, " "))
			}
			sched := dash(j.Schedule)
			if j.Paused && j.Schedule != "" {
				sched += " (paused)"
			}
			field("Schedule", sched)
			if j.NextRun != nil && !j.Paused {
				field("Next run", j.NextRun.Local().Format("2006-01-02 15:04"))
			}
			field("Timeout", fmt.Sprintf("%ds", j.TimeoutSec))
			field("Retries", fmt.Sprint(j.Retries))
			field("Concurrency", dash(j.Concurrency))
			field("History limit", fmt.Sprint(j.HistoryLimit))
			field("Network", dash(j.Network))
			field("Running", fmt.Sprint(j.Running))
			fmt.Println()
			fmt.Println("Recent runs:")
			if len(runs) == 0 {
				fmt.Println("  <none>")
			} else {
				t := newTable()
				waiting := waitingRetries(runs)
				t.head("  RUN", "TRIGGER", "STATUS", "ATTEMPT", "EXIT", "STARTED", "TOOK")
				for i, r := range runs {
					if i == 5 {
						break
					}
					t.row("  "+r.ID, r.Trigger, runStatus(r, waiting[r.ID]), dash(attemptLabel(r)), fmt.Sprint(r.ExitCode), ago(r.StartedAt), took(&r.StartedAt, r.FinishedAt))
				}
				t.flush()
			}
			printEvents(evs)
			return nil
		},
	}
}
