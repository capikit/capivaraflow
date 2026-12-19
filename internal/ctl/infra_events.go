package ctl

// Event history from the terminal: `capi infra events` (the workspace's,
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

	"capivaraflow/internal/domain"
)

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
		Short:   "Show what happened to deployments, pods, jobs, routes and images (starts, restarts, failed checks, rollouts, runs)",
		Long: `Lists the workspace's infrastructure events, most recent last. An event says
what capivaraflow did or noticed (a replica started, became ready or failed its
check, an image was pulled, a job run failed, a certificate was issued).
Repeated events are merged: COUNT says how many times it happened between
FIRST and LAST. Events are kept 3 days, at most 100 per object.

--watch keeps printing new and updated events until interrupted.`,
		Example: `  capi infra events
  capi infra events --warnings
  capi infra events --kind deployment
  capi infra events --kind job -w`,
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
	cmd.Flags().StringVar(&kind, "kind", "", "only deployment, pod, job, route or image")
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
