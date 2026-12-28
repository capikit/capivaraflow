package ctl

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
)

// A scenario is one request a person would really make to the assistant,
// with what must be there and work afterwards. `capi workflow assistant
// check` runs scenarios against a server and its model: the measure of how
// dependable the assistant is, taken before each release.
type scenario struct {
	Name string `yaml:"scenario"`
	// Ask is the first message; Then are the follow-ups, sent one by one.
	Ask     string        `yaml:"ask"`
	Then    []string      `yaml:"then"`
	Mode    string        `yaml:"mode"`
	Timeout time.Duration `yaml:"timeout"`
	// Given are the tables there before the request, each as the text of a
	// CSV file; withDays writes its dates.
	Given  map[string]string `yaml:"given"`
	Expect expectation       `yaml:"expect"`
}

// expectation is what the assistant must leave: first what it is made of,
// then what it does when somebody uses it.
type expectation struct {
	// Steps: step types its workflows must hold; "a|b" accepts either, and
	// app.form is a block of an app.
	Steps []string `yaml:"steps"`
	// MinSteps and MaxSteps bound the workflow's size (0: no bound).
	MinSteps int `yaml:"min_steps"`
	MaxSteps int `yaml:"max_steps"`
	// Mentions are words the settings of its steps or apps must hold.
	Mentions []any `yaml:"mentions"`
	// Public: something is open to everybody (true) or nothing is (false).
	Public *bool `yaml:"public"`

	// CheckRun: a check run of the draft (nothing is changed) succeeds. Plans
	// are words what it would do must hold.
	CheckRun bool  `yaml:"check_run"`
	Plans    []any `yaml:"plans"`

	// Requests, Forms and Runs use the draft for real, in this order.
	Requests []tryRequest `yaml:"requests"`
	Forms    []tryForm    `yaml:"forms"`
	Runs     int          `yaml:"runs"`

	// Rows: each is in a table it made, whatever the columns are called.
	Rows [][]any `yaml:"rows"`
	// MinRows is how many rows the tables it made hold, together.
	MinRows int `yaml:"min_rows"`
	// Unique names a column that never holds a value twice ("link|url").
	Unique string `yaml:"unique"`
	// Filled: every block of its apps that reads a table shows something.
	Filled bool `yaml:"filled"`
}

// tryRequest calls the workflow's webhook.
type tryRequest struct {
	Send map[string]any `yaml:"send"`
	// Approve answers the approval the run stops at.
	Approve *bool `yaml:"approve"`
	Status  int   `yaml:"status"`
	Says    []any `yaml:"says"`
}

// tryForm fills in the form people see, by words of its labels
// ("telefone|celular": 11 5555-0100).
type tryForm struct {
	Fill    map[string]any `yaml:"fill"`
	Approve *bool          `yaml:"approve"`
	// Refused: what was sent is not accepted, and nothing is kept.
	Refused bool `yaml:"refused"`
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

// scenarioResult is one scenario's outcome.
type scenarioResult struct {
	Name     string   `json:"scenario"`
	Passed   bool     `json:"passed"`
	Problems []string `json:"problems,omitempty"`
	Seconds  int      `json:"seconds"`
	Messages int      `json:"messages"`
	Steps    int      `json:"steps"`
	// TokensIn and TokensOut are what the model read and wrote.
	TokensIn  int `json:"tokensIn"`
	TokensOut int `json:"tokensOut"`
	// Said is the assistant's last message: what it told the person.
	Said string `json:"said,omitempty"`
	// Project and Workflow are where everything was left, with --keep.
	Project  string `json:"project,omitempty"`
	Workflow string `json:"workflow,omitempty"`
}

func assistantCheckCmd() *cobra.Command {
	var provider, model, output string
	var keep bool
	cmd := &cobra.Command{
		Use:   "check FILE...",
		Short: "Measure the assistant: have it build the workflow of each scenario file and judge the result",
		Long: `Runs scenarios against this server's assistant. A scenario is a YAML file with
a request a person would make and what must be there and work afterwards:

  scenario: Daily exchange rates
  ask: Every day at 9, get the dollar and euro rates and keep them in a table.
  then: ["Also make a page that shows them."]     # follow-ups, optional
  timeout: 10m
  expect:
    steps: [trigger.schedule, http.request, "table.insert|table.upsert", app.table]
    public: false          # nobody asked for a page open to everybody
    runs: 1                # the draft really runs, once
    min_rows: 2            # and the tables it made hold the two rates
    filled: true           # and every block of its page shows something

It can also call the webhook and read its answer (requests), fill in the form
(forms), answer approvals, start from tables with data (given), look for rows
(rows, unique) and for what a check run would do (check_run, plans). Every field
is described in https://github.com/capikit/capivaraflow/blob/main/docs/agent.md

Each scenario works in a project of its own, made for it. The assistant builds
in auto mode, what it built is used and judged, and the project goes away with
the workflows, tables, apps and infrastructure in it (--keep leaves it). A
question or an approval the assistant stops at fails the scenario. The command
ends with an error when a scenario fails, so a release can depend on it.

Run it on a test server: the workflows really run, and each scenario spends
the model's tokens.`,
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
				r := c.runScenario(cmd, s, providerID, model, keep)
				if r.Passed {
					passed++
				}
				results = append(results, r)
			}
			if err := render(output, results, func(t *table) {
				t.head("SCENARIO", "RESULT", "TIME", "STEPS", "MESSAGES", "TOKENS")
				for _, r := range results {
					verdict := "failed"
					if r.Passed {
						verdict = "passed"
					}
					t.row(r.Name, verdict, fmt.Sprintf("%ds", r.Seconds), fmt.Sprint(r.Steps), fmt.Sprint(r.Messages), fmt.Sprintf("%d in, %d out", r.TokensIn, r.TokensOut))
				}
			}); err != nil {
				return err
			}
			if output == "" || output == "table" {
				for _, r := range results {
					if len(r.Problems) > 0 {
						fmt.Printf("\n%s:\n  - %s\n", r.Name, strings.Join(r.Problems, "\n  - "))
					}
					if r.Project != "" {
						fmt.Printf("\n%s: left in the project %q\n", r.Name, r.Project)
					}
				}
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
	cmd.Flags().BoolVar(&keep, "keep", false, "leave the projects the scenarios made, to look at them")
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	return cmd
}
