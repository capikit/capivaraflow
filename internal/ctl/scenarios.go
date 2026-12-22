package ctl

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/domain"
)

// A scenario is one request a person would really make to the assistant,
// with what the workflow it builds must have. `capi workflow assistant
// check` runs scenarios against a server and its model: the measure of how
// dependable the assistant is, taken before each release.
type scenario struct {
	Name string `yaml:"scenario"`
	// Ask is the first message; Then are the follow-ups, sent one by one.
	Ask     string        `yaml:"ask"`
	Then    []string      `yaml:"then"`
	Mode    string        `yaml:"mode"`
	Timeout time.Duration `yaml:"timeout"`
	Expect  struct {
		// Steps: step types the workflow must hold; "a|b" accepts either.
		Steps []string `yaml:"steps"`
		// MinSteps and MaxSteps bound the workflow's size (0: no bound).
		MinSteps int `yaml:"min_steps"`
		MaxSteps int `yaml:"max_steps"`
		// CheckRun: a check run of the draft (nothing is changed) succeeds.
		CheckRun bool `yaml:"check_run"`
	} `yaml:"expect"`
}

func loadScenario(file string) (scenario, error) {
	var s scenario
	data, err := os.ReadFile(file)
	if err != nil {
		return s, err
	}
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil {
		return s, fmt.Errorf("%s: %w", file, err)
	}
	if strings.TrimSpace(s.Name) == "" || strings.TrimSpace(s.Ask) == "" {
		return s, fmt.Errorf("%s: a scenario needs `scenario` (its name) and `ask` (the message)", file)
	}
	if s.Mode == "" {
		s.Mode = "auto"
	}
	if s.Mode != "auto" && s.Mode != "plan" {
		return s, fmt.Errorf("%s: mode is auto or plan (ask would wait for approvals nobody gives)", file)
	}
	if s.Timeout <= 0 {
		s.Timeout = 10 * time.Minute
	}
	return s, nil
}

// judge compares the workflow the assistant left with what the scenario
// expects and returns what is missing, in words.
func (s scenario) judge(g domain.Graph) []string {
	var missing []string
	has := map[string]bool{}
	steps := 0
	for _, n := range g.Nodes {
		if !n.Disabled {
			has[n.Type] = true
			steps++
		}
	}
	for _, want := range s.Expect.Steps {
		found := false
		for _, t := range strings.Split(want, "|") {
			found = found || has[strings.TrimSpace(t)]
		}
		if !found {
			missing = append(missing, "no "+strings.ReplaceAll(want, "|", " or ")+" step")
		}
	}
	if s.Expect.MinSteps > 0 && steps < s.Expect.MinSteps {
		missing = append(missing, fmt.Sprintf("%d steps, at least %d expected", steps, s.Expect.MinSteps))
	}
	if s.Expect.MaxSteps > 0 && steps > s.Expect.MaxSteps {
		missing = append(missing, fmt.Sprintf("%d steps, at most %d expected", steps, s.Expect.MaxSteps))
	}
	return missing
}

// scenarioResult is one scenario's outcome.
type scenarioResult struct {
	Name     string   `json:"scenario"`
	Passed   bool     `json:"passed"`
	Problems []string `json:"problems,omitempty"`
	Seconds  int      `json:"seconds"`
	Messages int      `json:"messages"`
	Steps    int      `json:"steps"`
	Workflow string   `json:"workflow,omitempty"`
}

// runScenario makes a workflow, has the assistant build it and judges the
// result. The workflow is deleted afterwards unless keep is set.
func (c *Client) runScenario(ctx context.Context, cmd *cobra.Command, s scenario, provider, model string, keep bool) scenarioResult {
	res := scenarioResult{Name: s.Name}
	start := time.Now()
	fail := func(err error) scenarioResult {
		res.Problems = append(res.Problems, err.Error())
		res.Seconds = int(time.Since(start).Seconds())
		return res
	}
	var wf workflowSummary
	name := fmt.Sprintf("scenario: %s (%s)", s.Name, start.Format("01-02 15:04:05"))
	if err := c.Do(ctx, "POST", c.ws("/workflows"), map[string]any{"name": name}, &wf); err != nil {
		return fail(err)
	}
	path := "/workflows/" + wf.ID
	if keep {
		res.Workflow = wf.ID
	} else {
		defer func() { _ = c.Do(context.WithoutCancel(ctx), "DELETE", c.ws(path), nil, nil) }()
	}
	deadline := start.Add(s.Timeout)
	for _, text := range append([]string{s.Ask}, s.Then...) {
		body := map[string]any{"text": text, "mode": s.Mode, "model": model}
		if provider != "" {
			body["providerId"] = provider
		}
		if err := c.Do(ctx, "POST", c.ws(path+"/conversation/messages"), body, nil); err != nil {
			return fail(err)
		}
		conv, err := c.waitAssistant(ctx, cmd, path, deadline)
		res.Messages = len(conv.Messages)
		if err != nil {
			_ = c.Do(context.WithoutCancel(ctx), "POST", c.ws(path+"/conversation/stop"), nil, nil)
			return fail(err)
		}
	}
	var built domain.Workflow
	if err := c.Do(ctx, "GET", c.ws(path), nil, &built); err != nil {
		return fail(err)
	}
	res.Steps = len(built.Graph.Nodes)
	res.Problems = s.judge(built.Graph)
	if s.Expect.CheckRun && len(res.Problems) == 0 {
		var started struct {
			ExecutionID string `json:"executionId"`
		}
		if err := c.Do(ctx, "POST", c.ws(path+"/run"), map[string]any{"check": true}, &started); err != nil {
			return fail(fmt.Errorf("the check run did not start: %w", err))
		}
		ex, err := c.follow(ctx, started.ExecutionID, 5*time.Minute, false)
		switch {
		case err != nil:
			return fail(fmt.Errorf("the check run: %w", err))
		case ex.Status != "success":
			res.Problems = append(res.Problems, "the check run ended in "+ex.Status+": "+ex.Error)
		}
	}
	res.Passed = len(res.Problems) == 0
	res.Seconds = int(time.Since(start).Seconds())
	return res
}

// scenarioPoll is how often a scenario looks at the conversation.
var scenarioPoll = time.Second

// waitAssistant waits for the assistant to finish its turn. A question or
// an approval it stops at counts as a failure: nobody is there to answer.
func (c *Client) waitAssistant(ctx context.Context, cmd *cobra.Command, path string, deadline time.Time) (conversation, error) {
	for {
		select {
		case <-ctx.Done():
			return conversation{}, ctx.Err()
		case <-time.After(scenarioPoll):
		}
		conv, err := c.conversation(cmd, path)
		if err != nil {
			return conv, err
		}
		if len(conv.Pending) > 0 {
			return conv, fmt.Errorf("the assistant stopped to ask (%v): %s", conv.Pending[0]["kind"], interactionSummary(conv.Pending[0]))
		}
		if !conv.Busy {
			if conv.LastError != "" {
				return conv, fmt.Errorf("the assistant stopped: %s", conv.LastError)
			}
			return conv, nil
		}
		if time.Now().After(deadline) {
			return conv, errors.New("the assistant was still working when the scenario's time ended")
		}
	}
}

func assistantCheckCmd() *cobra.Command {
	var provider, model, output string
	var keep bool
	cmd := &cobra.Command{
		Use:   "check FILE...",
		Short: "Measure the assistant: have it build the workflow of each scenario file and judge the result",
		Long: `Runs scenarios against this server's assistant. A scenario is a YAML file with
a request a person would make and what the workflow must have afterwards:

  scenario: Daily exchange rates
  ask: Every day at 9, get the dollar and euro rates and keep them in a table.
  then: ["Also send me the rates by e-mail."]   # follow-ups, optional
  timeout: 10m
  expect:
    steps: [trigger.schedule, http.request, "table.insert|table.upsert"]
    min_steps: 3
    check_run: true        # a check run of the result succeeds

For each one a workflow is made, the assistant builds it in auto mode, the
result is compared with expect, and the workflow is deleted (--keep leaves it).
A question or approval the assistant stops at fails the scenario. The command
ends with an error when a scenario fails, so a release can depend on it.
Each scenario spends the model's tokens.`,
		Example: `  capi workflow assistant check scenarios/*.yaml
  capi workflow assistant check rates.yaml --provider "My provider" --model some-model --keep`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var list []scenario
			for _, f := range args {
				s, err := loadScenario(f)
				if err != nil {
					return err
				}
				list = append(list, s)
			}
			c, err := connect()
			if err != nil {
				return err
			}
			providerID := ""
			if provider != "" {
				p, err := c.findProvider(cmd, provider)
				if err != nil {
					return err
				}
				providerID = p.ID
			}
			var results []scenarioResult
			passed := 0
			for _, s := range list {
				fmt.Fprintf(os.Stderr, "Scenario %q...\n", s.Name)
				r := c.runScenario(cmd.Context(), cmd, s, providerID, model, keep)
				if r.Passed {
					passed++
				}
				results = append(results, r)
			}
			if err := render(output, results, func(t *table) {
				t.head("SCENARIO", "RESULT", "TIME", "STEPS", "MESSAGES", "PROBLEMS")
				for _, r := range results {
					verdict := "failed"
					if r.Passed {
						verdict = "passed"
					}
					t.row(r.Name, verdict, fmt.Sprintf("%ds", r.Seconds), fmt.Sprint(r.Steps), fmt.Sprint(r.Messages), strings.Join(r.Problems, "; "))
				}
			}); err != nil {
				return err
			}
			if passed != len(results) {
				return fmt.Errorf("%d of %d scenarios passed", passed, len(results))
			}
			fmt.Fprintf(os.Stderr, "%d of %d scenarios passed.\n", passed, len(results))
			return nil
		},
	}
	cmd.Flags().StringVar(&provider, "provider", "", "model provider (name or id); default: the workspace's")
	cmd.Flags().StringVar(&model, "model", "", "model; default: the provider's")
	cmd.Flags().BoolVar(&keep, "keep", false, "leave the workflows the scenarios made, to look at them")
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	return cmd
}
