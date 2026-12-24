package native

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// The Run job node starts one of the workspace's jobs (defined on the
// Infrastructure page) and, by default, waits for it to finish.
func jobNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "job.run", DisplayName: "Run job", Category: "infra", Icon: "play", Risk: nodes.RiskWrite, Check: true,
		Description: "Runs one of this workspace's jobs (a container that works until it finishes) and passes on its result.",
		Params: []nodes.ParamSpec{
			{Name: "job", Label: "Job", Type: nodes.TString, Placeholder: "render-video", Required: true,
				Description: "The job's name, as on the Infrastructure page."},
			{Name: "env", Label: "Extra environment variables", Type: nodes.TKeyValue,
				Description: "Added to the job's own variables for this run, e.g. the id of the item to process."},
			{Name: "wait", Label: "Wait until it finishes", Type: nodes.TBoolean, Default: true},
			{Name: "failOnError", Advanced: true, Label: "Stop the workflow when the job fails", Type: nodes.TBoolean, Default: true, ShowIf: map[string][]string{"wait": {"true"}}},
		},
		AgentHints: `Runs a job defined on the Infrastructure page (create it with the infra tools or ctl apply, kind: job). ` +
			`Use jobs for heavy or long work in a container (render a video, transcode audio, run a script with its own image) and share files through volumes. ` +
			`When waiting, a job with retries is tried again after failures and the step gets the final attempt. ` +
			`Output: {"job","run","status":"success|error|running","exitCode","output" (end of its logs),"error","attempt","attempts"}. ` +
			`Example: {"job":"render-video","env":{"VIDEO_ID":"{{ $json.id }}"}}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		runner, err := c.Jobs()
		if err != nil {
			return nil, err
		}
		out, err := perItem(c, 1, func(i int, _ domain.Item) ([]domain.Item, error) {
			name, err := c.String("job", i)
			if err != nil {
				return nil, err
			}
			if name = strings.ToLower(strings.TrimSpace(name)); name == "" {
				return nil, errors.New("set the job's name")
			}
			j, err := runner.Get(c.Ctx(), c.WorkspaceID(), name)
			if errors.Is(err, domain.ErrNotFound) {
				return nil, fmt.Errorf("no job named %s in this workspace; create it on the Infrastructure page", name)
			}
			if err != nil {
				return nil, err
			}
			env, err := keyValues(c, "env", i)
			if err != nil {
				return nil, err
			}
			if c.Check() {
				return []domain.Item{{"job": j.Name, "image": j.Image, "changed": true, "action": "run"}}, nil
			}
			wait, _ := c.Bool("wait", i)
			var run domain.JobRun
			if wait {
				ctx, cancel := context.WithTimeout(c.Ctx(), j.MaxDuration()+time.Minute) // every attempt and the waits between them
				defer cancel()
				run, err = runner.Run(ctx, j, "workflow", env)
			} else {
				run, err = runner.Launch(c.Ctx(), j, "workflow", env)
			}
			if err != nil {
				return nil, err
			}
			c.Audit("infra.job.run", j.Name, map[string]any{"run": run.ID})
			if fail, _ := c.Bool("failOnError", i); wait && fail && run.Status == "error" {
				return nil, fmt.Errorf("job %s failed: %s\n%s", j.Name, run.Error, lastLines(run.Output, 20))
			}
			return []domain.Item{{"job": j.Name, "run": run.ID, "status": run.Status, "exitCode": run.ExitCode,
				"output": run.Output, "error": run.Error, "attempt": run.Attempt, "attempts": run.Attempts}}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
