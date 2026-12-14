package ctl

// `llmflow infra apps history` and `rollback`: an application's revisions
// and going back to one, like `kubectl rollout history` and `undo`, through
// GET /services/{name}/revisions and POST /services/{name}/rollback.

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"llmflow/internal/domain"
)

func appHistoryCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:     "history NAME",
		Aliases: []string{"revisions"},
		Short:   "List an application's revisions: when, who, from where, what changed",
		Long: `Every change to what an application's copies run (image, command, variables,
ports, volumes, checks, configuration, stop and log settings, a restart) is a
numbered revision; the last 10 are kept. Scaling and stopping make none. The
current revision is marked with *. STATE is how its rollout went: progressing,
complete or failed (a failed update goes back to the last complete revision
unless auto_rollback is false).`,
		Example: `  llmflow infra apps history web
  llmflow infra apps history web -o yaml   # with each revision's full definition`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			s, err := c.service(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			var list []domain.ServiceRevision
			if err := c.Do(cmd.Context(), "GET", c.ws("/services/"+url.PathEscape(args[0])+"/revisions"), nil, &list); err != nil {
				return err
			}
			return render(output, list, func(t *table) {
				t.head("REVISION", "CREATED", "BY", "SOURCE", "STATE", "IMAGE", "CHANGES")
				for _, r := range list {
					num := fmt.Sprint(r.Number)
					if r.Number == s.Revision {
						num += "*"
					}
					changes := strings.Join(r.Changes, ",")
					if r.RestoredFrom > 0 {
						changes = strings.TrimPrefix(changes+fmt.Sprintf(",back to %d", r.RestoredFrom), ",")
					}
					t.row(num, ago(r.CreatedAt), dash(who(r)), r.Source, r.State, r.Spec.Image, dash(changes))
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	return cmd
}

func who(r domain.ServiceRevision) string {
	switch {
	case r.ActorName != "":
		return r.ActorName
	case r.Actor == domain.ActorSystem:
		return "llmflow"
	case r.Source == domain.RevisionWorkflow:
		return "workflow"
	}
	return r.Actor
}

func appRollbackCmd() *cobra.Command {
	var to int
	var wait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:     "rollback NAME",
		Aliases: []string{"undo"},
		Short:   "Go back to an earlier revision of an application (default: the one before)",
		Long: `Brings back the definition of an earlier revision (see "apps history") as a new
revision, which rolls out like any change: new copies first, old ones removed
once the new ones are ready. The number of copies and the stopped state stay
as they are.`,
		Example: `  llmflow infra apps rollback web
  llmflow infra apps rollback web --to 3 --wait`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var s serviceView
			body := map[string]any{"revision": to}
			if err := c.Do(cmd.Context(), "POST", c.ws("/services/"+url.PathEscape(args[0])+"/rollback"), body, &s); err != nil {
				return err
			}
			fmt.Printf("%s rolled back: now revision %d (image %s)\n", args[0], s.Revision, s.Image)
			if !wait {
				return nil
			}
			s, err = waitReady(cmd.Context(), c, args[0], timeout)
			if err != nil {
				return err
			}
			fmt.Printf("%s: %s\n", args[0], readiness(s))
			return nil
		},
	}
	cmd.Flags().IntVar(&to, "to", 0, "the revision to go back to (default: the one before the current)")
	cmd.Flags().BoolVar(&wait, "wait", false, "wait until the copies are ready")
	cmd.Flags().DurationVar(&timeout, "timeout", 2*time.Minute, "how long --wait waits")
	return cmd
}

// rolloutProblem tells why waiting for an application should stop: its
// current rollout failed, or it was rolled back after started began.
func rolloutProblem(s serviceView, started int) string {
	ro := s.Status.Rollout
	switch {
	case ro == nil:
		return ""
	case ro.State == domain.RolloutFailed:
		return "the update failed: " + ro.Reason
	case ro.State == domain.RolloutRolledBack && started > 0 && ro.Revision != started:
		return fmt.Sprintf("the update failed and was rolled back to revision %d: %s", ro.RestoredFrom, ro.Reason)
	}
	return ""
}
