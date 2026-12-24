package ctl

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"capivaraflow/internal/manifest"
)

// Applied is what applying one YAML document did.
type Applied struct {
	Kind    string
	Message string   // "workflow \"X\" updated, published as version 3"
	Notes   []string // "warning: …" / "error: …" lines about a workflow file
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
		out.Message, err = applyResource(ctx, c, kind, data, dryRun)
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
