package ctl

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// usageReport is GET /infra/usage.
type usageReport struct {
	Available  bool   `json:"available"`
	Note       string `json:"note"`
	Containers []struct {
		ID               string  `json:"id"`
		Name             string  `json:"name"`
		CPUPercent       float64 `json:"cpuPercent"`
		MemoryBytes      int64   `json:"memoryBytes"`
		MemoryLimitBytes int64   `json:"memoryLimitBytes"`
		CPULimit         float64 `json:"cpuLimit"`
	} `json:"containers"`
	Applications []struct {
		Name             string  `json:"name"`
		Replicas         int     `json:"replicas"`
		CPUPercent       float64 `json:"cpuPercent"`
		MemoryBytes      int64   `json:"memoryBytes"`
		MemoryLimitBytes int64   `json:"memoryLimitBytes"`
	} `json:"applications"`
}

// topCmd builds "apps top" and "containers top": what the running
// containers use now, like "kubectl top". CPU is in percent of one core.
func topCmd(apps bool) *cobra.Command {
	var output string
	what, example := "container", "  llmflow infra containers top"
	if apps {
		what, example = "application (its copies summed)", "  llmflow infra apps top\n  llmflow infra apps top -o json"
	}
	cmd := &cobra.Command{
		Use:     "top",
		Short:   "Show the CPU and memory each running " + what + " uses",
		Long:    "Shows what each running " + what + " uses now: CPU in percent of one core (200% is two cores busy) and memory in use, with the limit when one is set. It needs cgroups delegated to llmflow (or the Docker engine).",
		Example: example,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var rep usageReport
			if err := c.Do(cmd.Context(), "GET", c.ws("/infra/usage"), nil, &rep); err != nil {
				return err
			}
			if !rep.Available && output == "table" {
				return fmt.Errorf("resource usage is not available: %s", rep.Note)
			}
			if apps {
				return render(output, rep.Applications, func(t *table) {
					t.head("NAME", "COPIES", "CPU", "MEMORY")
					for _, a := range rep.Applications {
						t.row(a.Name, fmt.Sprint(a.Replicas), fmt.Sprintf("%.1f%%", a.CPUPercent), memory(a.MemoryBytes, a.MemoryLimitBytes))
					}
				})
			}
			return render(output, rep.Containers, func(t *table) {
				t.head("NAME", "CPU", "MEMORY")
				for _, ct := range rep.Containers {
					cpu := fmt.Sprintf("%.1f%%", ct.CPUPercent)
					if ct.CPULimit > 0 {
						cpu += fmt.Sprintf(" / %.0f%%", ct.CPULimit*100)
					}
					t.row(ct.Name, cpu, memory(ct.MemoryBytes, ct.MemoryLimitBytes))
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	return cmd
}

// memory shows bytes in use, and the limit when there is one.
func memory(used, limit int64) string {
	s := bytesHuman(used)
	if limit > 0 {
		s += " / " + bytesHuman(limit) + fmt.Sprintf(" (%.0f%%)", float64(used)/float64(limit)*100)
	}
	return s
}

func bytesHuman(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MiB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%.0f KiB", float64(n)/(1<<10))
	}
}

func imagePruneCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Remove every unused image (instance administrators)",
		Long: `Removes every image no container uses and no application, job or image
definition of any workspace names. The server also does this on its own when
the disk fills up (containers.image_gc_high), least recently used first.`,
		Example: `  llmflow infra images prune`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			var res struct {
				Removed []struct {
					ID     string   `json:"id"`
					Tags   []string `json:"tags"`
					SizeMB float64  `json:"sizeMb"`
				} `json:"removed"`
				FreedMB   float64 `json:"freedMb"`
				DiskAfter float64 `json:"diskAfter"`
			}
			if err := c.Do(cmd.Context(), "POST", c.ws("/images/prune"), nil, &res); err != nil {
				return err
			}
			if output != "table" {
				return render(output, res, nil)
			}
			for _, im := range res.Removed {
				name := shortID(im.ID)
				if len(im.Tags) > 0 {
					name = strings.Join(im.Tags, ", ")
				}
				fmt.Printf("removed %s (%.0f MB)\n", name, im.SizeMB)
			}
			fmt.Printf("%d images removed, %.0f MB freed; the disk is %.0f%% full\n", len(res.Removed), res.FreedMB, res.DiskAfter)
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	return cmd
}
