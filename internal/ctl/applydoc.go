package ctl

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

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
	Notes   []string // "warning: …" / "error: …" lines about a workflow or table file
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
	Strict  bool // refuse a workflow file that has warnings
}

// ApplyWith is Apply with every option.
func ApplyWith(ctx context.Context, c *Client, data []byte, o ApplyOptions) (Applied, error) {
	publish, dryRun := o.Publish, o.DryRun
	kind, err := manifest.Kind(data)
	if err != nil {
		return Applied{}, err
	}
	out := Applied{Kind: kind}
	if kind != "workflow" {
		out, err = applyResource(ctx, c, kind, data, dryRun)
		out.Kind = kind
		return out, err
	}
	q := url.Values{}
	if publish {
		q.Set("publish", "1")
	}
	if dryRun {
		q.Set("dry_run", "1")
	}
	if o.Strict {
		q.Set("strict", "1")
	}
	var res applyResult
	err = c.Do(ctx, "POST", c.ws("/workflows/apply?"+q.Encode()), data, &res)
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
