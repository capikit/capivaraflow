package ctl

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"capivaraflow/internal/infra/resource"
)

// buildWaitFlags are the flags that make capi infra build run wait for the
// build it starts.
func buildWaitFlags(cmd *cobra.Command, wait *bool, timeout *time.Duration) {
	cmd.Example = `  capi infra build run shop
  capi infra build run shop --wait && capi container restart shop`
	cmd.Flags().BoolVar(wait, "wait", false, "wait until the build ends, say how it ended and fail when it failed")
	cmd.Flags().DurationVar(timeout, "timeout", 30*time.Minute, "how long --wait waits")
}

// lastBuild is how the last build of a definition goes or ended.
type lastBuild struct {
	State, Message string
	Details        struct {
		Image string
		// StartedAt tells one build from the next.
		StartedAt, BuiltAt time.Time
		Steps, Cached      int
	}
}

// readBuild reads it from the server's answer about the definition.
func readBuild(answer any) (lastBuild, error) {
	var o struct{ Status lastBuild }
	raw, err := json.Marshal(answer)
	if err == nil {
		err = json.Unmarshal(raw, &o)
	}
	return o.Status, err
}

// waitBuilt waits for the build that began with the answer started, and says
// how it ended: with an error, after the last lines of its log, when it
// failed. Another one may begin as soon as it ends (the definition changed
// meanwhile, or somebody asked for it): that one is not waited for.
func waitBuilt(ctx context.Context, c *Client, name string, started any, timeout time.Duration, output string) error {
	mine, err := readBuild(started)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		var answer any
		var now lastBuild
		if err = c.Do(ctx, "GET", c.resourcePath("build", name), nil, &answer); err == nil {
			now, err = readBuild(answer)
		}
		if err != nil && ctx.Err() == nil {
			return err
		}
		another := !now.Details.StartedAt.Equal(mine.Details.StartedAt)
		if err == nil && (another || now.State != resource.StateProgressing) {
			if output != "" {
				if err := render(output, answer, nil); err != nil {
					return err
				}
			}
			// What was built last is still told while another build goes on.
			if now.State == resource.StateReady || another && !now.Details.BuiltAt.Before(mine.Details.StartedAt) {
				if output == "" {
					fmt.Println(now.line(another))
				}
				return nil
			}
			return c.buildFailed(ctx, name, now, another)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("stopped waiting; %s is still being built: capi infra build logs %s", name, name)
		case <-time.After(waitEvery):
		}
	}
}

// line says what was built.
func (b lastBuild) line(another bool) string {
	d := b.Details
	s := fmt.Sprintf("built %s: %d steps, %d from cache", d.Image, d.Steps, d.Cached)
	switch {
	case another:
		s += "; another build of it began since"
	case !d.StartedAt.IsZero():
		s += ", " + lasted(d.BuiltAt.Sub(d.StartedAt))
	}
	return s
}

// buildFailed shows the end of the log of a build that failed, and is the
// error it ended with.
func (c *Client) buildFailed(ctx context.Context, name string, b lastBuild, another bool) error {
	if another {
		return fmt.Errorf("building %s failed, and another build of it began since: capi infra build logs %s", name, name)
	}
	var log struct{ Status, Output string }
	if err := c.Do(ctx, "POST", c.resourcePath("build", name, "actions", "logs"), map[string]any{}, &log); err == nil && log.Status == "failed" {
		// The error is its last line, and is said after it.
		text := strings.TrimSuffix(strings.TrimRight(log.Output, "\n"), "error: "+b.Message)
		lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
		if text = strings.Join(lines[max(0, len(lines)-20):], "\n"); text != "" {
			fmt.Fprintln(stderr, text)
		}
	}
	return fmt.Errorf("building %s failed: %s", name, b.Message)
}
