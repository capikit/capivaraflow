package ctl

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"capivaraflow/internal/infra/resource"
)

// infraSummary is GET /infra/summary: the overview the web shows first.
type infraSummary struct {
	Kinds      map[string]tally `json:"kinds"`
	Containers tally            `json:"containers"`
	Failed     []struct {
		Kind    string `json:"kind"`
		Name    string `json:"name"`
		Reason  string `json:"reason,omitempty"`
		Message string `json:"message,omitempty"`
	} `json:"failed"`
	Unavailable []string `json:"unavailable,omitempty"`
}

type tally struct {
	Total int `json:"total"`
	OK    int `json:"ok"`
	Busy  int `json:"busy"`
	Bad   int `json:"bad"`
	Off   int `json:"off"`
}

// infraStatusCmd builds `capi infra status`: every kind counted by state, then
// what does not work and why.
func infraStatusCmd() *cobra.Command {
	var output, project string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show every kind counted by state, and what does not work",
		Long: `Shows the overview of the workspace's infrastructure, as the web's first
Infrastructure screen: how many of each kind there are and how they are doing
(OK ready, BUSY starting or changing, FAILED, OFF stopped or idle), the
containers, then each resource that failed with its reason. capi infra alone
shows the same.`,
		Example: `  capi infra status
  capi infra status --project Shop
  capi infra status -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return showStatus(cmd, output, project) },
	}
	projectFlag(cmd, &project, "resources")
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	return cmd
}

func showStatus(cmd *cobra.Command, output, project string) error {
	c, err := connect()
	if err != nil {
		return err
	}
	var sum infraSummary
	if err := c.Do(cmd.Context(), "GET", c.ws("/infra/summary")+projectQuery(project), nil, &sum); err != nil {
		return err
	}
	if err := render(output, sum, func(t *table) {
		t.head("KIND", "TOTAL", "OK", "BUSY", "FAILED", "OFF")
		for _, k := range resource.KindNames() {
			n, ok := sum.Kinds[k]
			if !ok {
				continue
			}
			t.row(k, fmt.Sprint(n.Total), fmt.Sprint(n.OK), fmt.Sprint(n.Busy), fmt.Sprint(n.Bad), fmt.Sprint(n.Off))
		}
		n := sum.Containers
		t.row("containers", fmt.Sprint(n.Total), fmt.Sprint(n.OK), "", "", fmt.Sprint(n.Off))
	}); err != nil || (output != "table" && output != "") {
		return err
	}
	if len(sum.Failed) == 0 {
		fmt.Fprintln(os.Stdout, "\nEverything works.")
		return nil
	}
	fmt.Fprintf(os.Stdout, "\nNot working (%d):\n", len(sum.Failed))
	for _, f := range sum.Failed {
		why := f.Message
		if why == "" {
			why = f.Reason
		}
		fmt.Fprintf(os.Stdout, "  %s/%s: %s\n", f.Kind, f.Name, why)
	}
	return nil
}
