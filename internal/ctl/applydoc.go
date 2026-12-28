package ctl

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/manifest"
)

// Applied is what applying one YAML document did, or would do in a dry run.
type Applied struct {
	Kind string
	// Name, Action (created, updated, unchanged) and Changes tell of the
	// workflow, app or table of the document; a document of infrastructure
	// may hold several resources and only has a message.
	Name    string
	Action  string
	Changes []resource.Change
	Version int      // the version a workflow was published as
	Message string   // "workflow \"X\" updated, published as version 3"
	Notes   []string // "warning: …" / "error: …" lines about a workflow, app or table file
}

// refused says whether the notes already tell why the file was not applied.
func (a Applied) refused() bool {
	return slices.ContainsFunc(a.Notes, func(n string) bool { return strings.HasPrefix(n, "error: ") })
}

// Apply applies one YAML document of any kind (workflow, app, table,
// infrastructure) through the REST API, the way
// capi apply does. publish also publishes a workflow and turns its
// triggers on. The server's manifests folder uses it too.
func Apply(ctx context.Context, c *Client, data []byte, publish, dryRun bool) (Applied, error) {
	return ApplyWith(ctx, c, data, ApplyOptions{Publish: publish, DryRun: dryRun})
}

// ApplyOptions are how capi apply applies a file.
type ApplyOptions struct {
	Publish bool // also publish a workflow and turn its triggers on
	DryRun  bool // only check the file
	Strict  bool // refuse a workflow or an app file that has warnings
	// Tables are the ones other files of the same command make: to use one is
	// no mistake, even before it is there.
	Tables []string
}

// inputFile is a file given with -f.
type inputFile struct {
	name string
	data []byte
}

// readInputs reads every file before anything is done with the first one, and
// names the tables they make.
func readInputs(names []string) (files []inputFile, tables []string, err error) {
	for _, name := range names {
		data, err := readInput(name)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, inputFile{name, data})
		tables = append(tables, tablesMade(data)...)
	}
	return files, tables, nil
}

// tablesMade are the tables a file makes: a table file, steps that add rows,
// forms.
func tablesMade(data []byte) []string {
	switch kind, _ := manifest.Kind(data); kind {
	case "table":
		if t, err := manifest.ParseTable(data); err == nil {
			return []string{t.Table}
		}
	case "app":
		if a, err := manifest.ParseApp(data); err == nil {
			return manifest.AppTablesMade(a)
		}
	case "workflow":
		if m, _ := manifest.Parse(data); m != nil {
			return m.TablesMade()
		}
	}
	return nil
}

// appNotes says what a person would miss in an app: settings its blocks do
// not have, links that lead nowhere, tables that are not there. tables are
// the ones that come with the same command.
func appNotes(ctx context.Context, c *Client, a domain.App, tables []string) ([]string, error) {
	notes := domain.AppNotes(a)
	if len(manifest.AppMissingTables(a, tables)) == 0 {
		return notes, nil
	}
	var have []tableInfo
	if err := c.Do(ctx, "GET", c.ws("/tables"), nil, &have); err != nil {
		return nil, err
	}
	for _, t := range have {
		tables = append(tables, t.Name)
	}
	return append(notes, manifest.AppMissingTables(a, tables)...), nil
}

// leveled writes notes as the lines a command prints.
func leveled(level string, notes []string) []string {
	out := make([]string, len(notes))
	for i, n := range notes {
		out[i] = level + ": " + n
	}
	return out
}

// ApplyWith is Apply with every option.
func ApplyWith(ctx context.Context, c *Client, data []byte, o ApplyOptions) (Applied, error) {
	kind, err := manifest.Kind(data)
	if err != nil {
		return Applied{}, err
	}
	out := Applied{Kind: kind}
	if kind != "workflow" {
		out, err = applyResource(ctx, c, kind, data, o)
		out.Kind = kind
		return out, err
	}
	res, err := applyWorkflowFile(ctx, c, data, o)
	if err != nil && !errors.Is(err, errUnprocessable) {
		return out, err
	}
	var errs []string
	for _, p := range res.Problems {
		level := "error"
		if p.Warning {
			level = "warning"
		} else {
			errs = append(errs, p.String())
		}
		out.Notes = append(out.Notes, fmt.Sprintf("%s: %s", level, p))
	}
	if errors.Is(err, errUnprocessable) {
		if len(errs) > 0 {
			return out, errors.New(strings.Join(errs, "; "))
		}
		return out, err
	}
	if res.Workflow != nil {
		out.Name = res.Workflow.Name
	}
	out.Action, out.Changes = desk.ActUnchanged, res.Changes
	switch {
	case res.Created:
		out.Action = desk.ActCreated
	case res.Changed:
		out.Action = desk.ActUpdated
	}
	verb := out.Action
	if res.DryRun && verb != desk.ActUnchanged {
		verb = "would be " + verb
	}
	out.Message = fmt.Sprintf("workflow %q %s", out.Name, verb)
	switch {
	case res.Published != nil:
		out.Version = res.Published.Number
		out.Message += fmt.Sprintf(", published as version %d", res.Published.Number)
	case res.DryRun && res.Publishes && !res.Changed:
		out.Message += ", and would be published"
	}
	if res.Publishes && out.Action == desk.ActUnchanged {
		out.Action = desk.ActUpdated // the file is as the draft, but not as what runs
	}
	for _, o := range res.Released {
		out.Message += "\n" + o.Message
	}
	return out, nil
}

// applyWorkflowFile sends a workflow file to the server, which reads, checks
// and saves it.
func applyWorkflowFile(ctx context.Context, c *Client, data []byte, o ApplyOptions) (res applyResult, err error) {
	q := url.Values{}
	for name, on := range map[string]bool{"publish": o.Publish, "dry_run": o.DryRun, "strict": o.Strict} {
		if on {
			q.Set(name, "1")
		}
	}
	if len(o.Tables) > 0 {
		q.Set("tables", strings.Join(o.Tables, ","))
	}
	err = c.Do(ctx, "POST", c.ws("/workflows/apply?"+q.Encode()), data, &res)
	return res, err
}
