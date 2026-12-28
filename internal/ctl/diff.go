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
	cmd.Flags().BoolVar(&strict, "strict", false, "refuse workflow files that have warnings (an unknown setting)")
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
	results := []outcome{}
	var infra []byte
	bad := 0
	for _, f := range files {
		data, err := readInput(f)
		if err != nil {
			return err
		}
		kind, err := manifest.Kind(data)
		if err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		if kind == "infra" {
			infra = append(append(infra, "\n---\n"...), data...)
			continue
		}
		var o outcome
		var notes []string
		switch kind {
		case "app":
			o, err = diffApp(ctx, c, data)
		case "table":
			o, notes, err = diffTable(ctx, c, data)
		default:
			o, notes, err = diffWorkflow(ctx, c, data, strict)
		}
		for _, n := range notes {
			fmt.Fprintf(os.Stderr, "%s: %s\n", f, n)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: error: %v\n", f, err)
			bad++
			continue
		}
		o.Kind, o.DryRun = kind, true
		results = append(results, o)
	}
	if len(infra) > 0 {
		var res struct {
			Results []outcome `json:"results"`
		}
		err = c.Do(ctx, "POST", c.ws("/infra/diff"), map[string]any{"yaml": string(infra), "dryRun": true}, &res)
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

func diffWorkflow(ctx context.Context, c *Client, data []byte, strict bool) (outcome, []string, error) {
	q := url.Values{"dry_run": {"1"}}
	if strict {
		q.Set("strict", "1")
	}
	var res applyResult
	var notes, errs []string
	err := c.Do(ctx, "POST", c.ws("/workflows/apply?"+q.Encode()), data, &res)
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

func diffApp(ctx context.Context, c *Client, data []byte) (outcome, error) {
	a, err := appOfFile(ctx, c, data)
	if err != nil {
		return outcome{}, err
	}
	o := outcome{Name: a.Slug, Action: "created"}
	cur, changes, err := appChanges(ctx, c, a, data)
	if err != nil || cur.ID == "" {
		return o, err
	}
	o.Changes, o.Action = changes, "unchanged"
	if len(changes) > 0 {
		o.Action = "updated"
	}
	return o, nil
}

// appChanges compares the app of a file with the one of its slug in the
// server: cur is that one (no ID when there is none), and no changes mean
// that applying the file would write what is already there.
func appChanges(ctx context.Context, c *Client, a domain.App, data []byte) (cur domain.App, changes []resource.Change, err error) {
	if err := c.Do(ctx, "GET", c.ws("/apps/"+url.PathEscape(a.Slug)), nil, &cur); err != nil {
		return domain.App{}, nil, unlessMissing(err)
	}
	names, err := c.workflowNames(ctx)
	if err != nil {
		return cur, nil, err
	}
	before, err := manifest.ExportApp(cur, names.Name)
	if err != nil {
		return cur, nil, err
	}
	after, err := manifest.ExportApp(a, func(ref string) string { return names.Name(names.OrSame(ref)) })
	if err != nil {
		return cur, nil, err
	}
	if changes, err = manifest.Changes(before, after); err != nil {
		return cur, nil, err
	}
	if a.ProjectID != "" && a.ProjectID != cur.ProjectID {
		changes = append(changes, resource.Change{Field: "project", After: manifest.FileProject(data)})
	}
	return cur, changes, nil
}

func diffTable(ctx context.Context, c *Client, data []byte) (outcome, []string, error) {
	t, err := manifest.ParseTable(data)
	if err != nil {
		return outcome{}, nil, err
	}
	pid, fid, err := c.placeIDs(ctx, t.Project, t.Folder)
	if err != nil {
		return outcome{}, nil, err
	}
	o := outcome{Name: t.Table, Action: "created"}
	var cur tableInfo
	if err := c.Do(ctx, "GET", c.ws(tablePath(t.Table)), nil, &cur); err != nil {
		return o, nil, unlessMissing(err)
	}
	have := map[string]string{}
	for _, col := range cur.Columns {
		have[col.Name] = col.Type
	}
	var notes []string
	for _, col := range t.Columns {
		switch old, ok := have[col.Name]; {
		case !ok:
			o.Changes = append(o.Changes, resource.Change{Field: "columns." + col.Name, After: col.Type})
		case col.Type != "" && old != col.Type:
			notes = append(notes, fmt.Sprintf("warning: column %s stays %s; apply does not change a column's type", col.Name, old))
		}
	}
	if t.Project != "" && (pid != cur.ProjectID || fid != cur.FolderID) {
		place := t.Project
		if t.Folder != "" {
			place += "/" + t.Folder
		}
		o.Changes = append(o.Changes, resource.Change{Field: "project", After: place})
	}
	o.Action = "unchanged"
	if len(o.Changes) > 0 {
		o.Action = "updated"
	}
	return o, notes, nil
}

// unlessMissing is nil for "there is none", which diff says as "created".
func unlessMissing(err error) error {
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return nil
	}
	return err
}
