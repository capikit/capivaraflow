package ctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/manifest"
)

func diffCmd() *cobra.Command {
	var files []string
	var output string
	var strict bool
	cmd := &cobra.Command{
		Use:   "diff -f FILE",
		Short: "Show what capi apply would change, without changing it",
		Long: `Compares files with what the server has: workflows (their draft), apps,
tables and infrastructure. It says what would be created or updated and, for
what exists, each field that differs: + added, - removed, ~ changed. Secrets are never shown.

It also checks the files: one that capi apply would refuse is an error here.`,
		Example: `  capi diff -f daily-report.yaml
  capi diff -f workflows/*.yaml --strict
  capi diff -f api.yaml -o json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(files) == 0 {
				return errors.New("name a file with -f (or -f - for standard input)")
			}
			return diffFiles(cmd.Context(), append(files, args...), strict, output)
		},
	}
	cmd.Flags().StringSliceVarP(&files, "file", "f", nil, "workflow, app, table or infrastructure file (repeat for several; - for standard input)")
	cmd.Flags().BoolVar(&strict, "strict", false, "refuse workflow and app files that have warnings (an unknown setting, a table that is not there)")
	cmd.Flags().StringVarP(&output, "output", "o", "", "yaml or json")
	return cmd
}

// diffFiles prints what applying the files would change. Infrastructure is
// compared together, since a resource may use one of another file.
func diffFiles(ctx context.Context, files []string, strict bool, output string) error {
	c, err := connect()
	if err != nil {
		return err
	}
	inputs, tables, err := readInputs(files)
	if err != nil {
		return err
	}
	opts := ApplyOptions{DryRun: true, Strict: strict, Tables: tables}
	results := []outcome{}
	var infra []byte
	apps := []string{} // a domain may lead to one of them
	bad := 0
	for _, in := range inputs {
		f, data := in.name, in.data
		kind, err := manifest.Kind(data)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: error: %v\n", f, err)
			bad++
			continue
		}
		if kind == "infra" {
			infra = append(append(infra, "\n---\n"...), data...)
			continue
		}
		var o outcome
		var notes []string
		switch kind {
		case "app":
			o, notes, err = diffApp(ctx, c, data, opts)
		case "table":
			o, notes, err = diffTable(ctx, c, data)
		default:
			o, notes, err = diffWorkflow(ctx, c, data, opts)
		}
		for _, n := range notes {
			fmt.Fprintf(os.Stderr, "%s: %s\n", f, n)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: error: %v\n", f, err)
			bad++
			continue
		}
		if kind == "app" {
			apps = append(apps, o.Name)
		}
		o.Kind, o.DryRun = kind, true
		results = append(results, o)
	}
	if len(infra) > 0 {
		var res struct {
			Results []outcome `json:"results"`
		}
		err = c.Do(ctx, "POST", c.ws("/infra/diff"), map[string]any{"yaml": string(infra), "dryRun": true, "apps": apps}, &res)
		var ae *APIError
		if errors.As(err, &ae) && len(ae.Body) > 0 {
			_ = json.Unmarshal(ae.Body, &res)
		}
		results = append(results, res.Results...)
	}
	if perr := printOutcomes(results, output); perr != nil {
		return perr
	}
	if err == nil && bad > 0 {
		err = fmt.Errorf("%d file(s) with errors", bad)
	}
	return err
}

func diffWorkflow(ctx context.Context, c *Client, data []byte, opts ApplyOptions) (outcome, []string, error) {
	var notes, errs []string
	res, err := applyWorkflowFile(ctx, c, data, opts)
	for _, p := range res.Problems {
		if p.Warning {
			notes = append(notes, "warning: "+p.String())
		} else {
			errs = append(errs, p.String())
		}
	}
	if len(errs) > 0 {
		return outcome{}, notes, errors.New(strings.Join(errs, "; "))
	}
	if err != nil {
		return outcome{}, notes, err
	}
	o := outcome{Action: "unchanged", Changes: res.Changes}
	if res.Workflow != nil {
		o.Name = res.Workflow.Name
	}
	switch {
	case res.Created:
		o.Action = "created"
	case res.Changed:
		o.Action = "updated"
		if len(res.Changes) == 0 {
			notes = append(notes, "note: what differs is not shown: a secret, or something the file does not say")
		}
	}
	return o, notes, nil
}

func diffApp(ctx context.Context, c *Client, data []byte, opts ApplyOptions) (outcome, []string, error) {
	_, _, o, notes, err := compareApp(ctx, c, data, opts)
	return o, notes, err
}

// compareApp reads an app file, says what a person would miss in the app
// (notes) and compares it with the one of the workspace (cur, empty when there
// is none yet).
func compareApp(ctx context.Context, c *Client, data []byte, opts ApplyOptions) (a, cur domain.App, o outcome, notes []string, err error) {
	if a, err = appOfFile(ctx, c, data); err != nil {
		return a, cur, o, nil, err
	}
	if notes, err = appNotes(ctx, c, a, opts.Tables); err != nil {
		return a, cur, o, nil, err
	}
	if opts.Strict && len(notes) > 0 {
		return a, cur, o, leveled("error", notes), errors.New(strings.Join(notes, "; "))
	}
	notes = leveled("warning", notes)
	o = outcome{Name: a.Slug, Action: desk.ActCreated}
	if err := c.Do(ctx, "GET", c.ws("/apps/"+url.PathEscape(a.Slug)), nil, &cur); err != nil {
		return a, cur, o, notes, unlessMissing(err)
	}
	names, err := c.workflowNames(ctx)
	if err != nil {
		return a, cur, o, notes, err
	}
	var found []resource.Change
	before, err := manifest.ExportApp(cur, func(ref string) string {
		if names.OrSame(ref) != ref { // its workflow was not there yet when the app was saved
			found = append(found, resource.Change{Field: "workflow", After: ref})
		}
		return names.Name(ref)
	})
	if err != nil {
		return a, cur, o, notes, err
	}
	after, err := manifest.ExportApp(a, func(ref string) string { return names.Name(names.OrSame(ref)) })
	if err != nil {
		return a, cur, o, notes, err
	}
	if o.Changes, err = manifest.Changes(before, after); err != nil {
		return a, cur, o, notes, err
	}
	if len(o.Changes) == 0 {
		o.Changes = found
	}
	if a.ProjectID != "" && a.ProjectID != cur.ProjectID {
		o.Changes = append(o.Changes, resource.Change{Field: "project", After: manifest.FileProject(data)})
	}
	o.Action = desk.ActUnchanged
	if len(o.Changes) > 0 {
		o.Action = desk.ActUpdated
	}
	return a, cur, o, notes, nil
}

func diffTable(ctx context.Context, c *Client, data []byte) (outcome, []string, error) {
	ch, err := compareTable(ctx, c, data)
	if err != nil {
		return outcome{}, nil, err
	}
	return ch.outcome(), ch.notes, nil
}

// unlessMissing is nil for "there is none", which diff says as "created".
func unlessMissing(err error) error {
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return nil
	}
	return err
}
