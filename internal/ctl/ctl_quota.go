package ctl

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

type quotaView struct {
	Quota struct {
		CPUs     float64 `json:"cpus"`
		MemoryMB int64   `json:"memoryMb"`
		Replicas int     `json:"replicas"`
	} `json:"quota"`
	Used struct {
		CPUs     float64 `json:"cpus"`
		MemoryMB int64   `json:"memoryMb"`
		Replicas int     `json:"replicas"`
	} `json:"used"`
	Unlimited []string `json:"unlimited"`
}

func capText[T int | int64 | float64](used, limit T, unit string) string {
	if limit <= 0 {
		return fmt.Sprintf("%v%s (no cap)", used, unit)
	}
	return fmt.Sprintf("%v%s of %v%s", used, unit, limit, unit)
}

func quotaCmd() *cobra.Command {
	var output string
	var cpus float64
	var memory int64
	var copies int
	var clear bool
	cmd := &cobra.Command{
		Use:   "quota",
		Short: "The workspace's quota and what its containers and jobs use (administrators of the server set it)",
		Long: `Shows the workspace's quota: the CPUs, memory and copies its containers
and running jobs may use in all (a container counts its limits times its
copies; a job run counts its limits while it runs). With a memory or CPU cap,
every container and job needs that limit.

Administrators of the server set it with the flags; 0 removes a cap and --clear
removes them all. Lowering a quota below what is in use stops nothing: changes
that would use more are refused until the workspace is back under it.`,
		Example: `  capi workspace quota
  capi workspace quota --memory 4096 --cpus 4 --copies 10
  capi workspace quota --clear`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var v quotaView
			f := cmd.Flags()
			copiesSet := f.Changed("copies") || f.Changed("replicas")
			if clear || f.Changed("cpus") || f.Changed("memory") || copiesSet {
				if err := c.Do(cmd.Context(), "GET", c.ws("/quota"), nil, &v); err != nil {
					return err
				}
				q := map[string]any{"cpus": v.Quota.CPUs, "memoryMb": v.Quota.MemoryMB, "replicas": v.Quota.Replicas}
				if clear {
					q = map[string]any{}
				}
				if f.Changed("cpus") {
					q["cpus"] = cpus
				}
				if f.Changed("memory") {
					q["memoryMb"] = memory
				}
				if copiesSet {
					q["replicas"] = copies
				}
				v = quotaView{} // a cap that is gone is left out of the answer
				if err := c.Do(cmd.Context(), "PUT", c.ws("/quota"), q, &v); err != nil {
					return err
				}
			} else if err := c.Do(cmd.Context(), "GET", c.ws("/quota"), nil, &v); err != nil {
				return err
			}
			return render(output, v, func(t *table) {
				t.head("RESOURCE", "IN USE")
				t.row("CPUs", capText(v.Used.CPUs, v.Quota.CPUs, ""))
				t.row("memory", capText(v.Used.MemoryMB, v.Quota.MemoryMB, " MB"))
				t.row("copies", capText(v.Used.Replicas, v.Quota.Replicas, ""))
				t.flush()
				if len(v.Unlimited) > 0 {
					fmt.Printf("\nNot counted until they get a limit: %s\n", strings.Join(v.Unlimited, ", "))
				}
			})
		},
	}
	outputFlag(cmd, &output)
	cmd.Flags().Float64Var(&cpus, "cpus", 0, "CPUs in all (0: no cap)")
	cmd.Flags().Int64Var(&memory, "memory", 0, "memory in MB in all (0: no cap)")
	cmd.Flags().IntVar(&copies, "copies", 0, "copies of containers in all (0: no cap)")
	cmd.Flags().IntVar(&copies, "replicas", 0, "the older name of --copies")
	_ = cmd.Flags().MarkHidden("replicas")
	cmd.Flags().BoolVar(&clear, "clear", false, "remove the quota")
	return cmd
}
