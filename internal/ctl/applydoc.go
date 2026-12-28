package ctl

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/manifest"
)

// Applied is what applying one YAML document did.
type Applied struct {
	Kind    string
	Message string   // "workflow \"X\" updated, published as version 3"
	Notes   []string // "warning: …" / "error: …" lines about a workflow or an app file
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
// names the tables they make: table files, steps that add rows, forms.
func readInputs(names []string) (files []inputFile, tables []string, err error) {
	for _, name := range names {
		data, err := readInput(name)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, inputFile{name, data})
		switch kind, _ := manifest.Kind(data); kind {
		case "table":
			if t, err := manifest.ParseTable(data); err == nil {
				tables = append(tables, t.Table)
			}
		case "app":
			if a, err := manifest.ParseApp(data); err == nil {
				tables = append(tables, manifest.AppTablesMade(a)...)
			}
		case "workflow":
			if m, _ := manifest.Parse(data); m != nil {
				tables = append(tables, m.TablesMade()...)
			}
		}
	}
	return files, tables, nil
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
		out.Message, out.Notes, err = applyResource(ctx, c, kind, data, o)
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
	name := ""
	if res.Workflow != nil {
		name = res.Workflow.Name
	}
	verb := "unchanged"
	switch {
	case res.Created && res.DryRun:
		verb = "would be created"
	case res.Created:
		verb = "created"
	case res.Changed && res.DryRun:
		verb = "would be updated"
	case res.Changed:
		verb = "updated"
	}
	out.Message = fmt.Sprintf("workflow %q %s", name, verb)
	if res.Published != nil {
		out.Message += fmt.Sprintf(", published as version %d", res.Published.Number)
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
