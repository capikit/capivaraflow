package desk

import (
	"fmt"

	"capivaraflow/internal/infra/resource"
)

// Outcome is what a change did (or, in a dry run, would do).
type Outcome struct {
	Kind    string            `json:"kind"`
	Name    string            `json:"name"`
	Action  string            `json:"action"` // created | updated | unchanged | deleted
	DryRun  bool              `json:"dryRun,omitempty"`
	Changes []resource.Change `json:"changes,omitempty"`
	Message string            `json:"message"`
	Object  *resource.Object  `json:"object,omitempty"`
}

// Outcome actions.
const (
	ActCreated   = "created"
	ActUpdated   = "updated"
	ActUnchanged = "unchanged"
	ActDeleted   = "deleted"
)

// Done is the outcome of a change that went well.
func Done(k resource.Kind, o resource.Object, action string, changes []resource.Change, opt Opts) Outcome {
	verb := action
	if opt.DryRun && action != ActUnchanged {
		verb = "would be " + action
	}
	return Outcome{Kind: k.Name, Name: o.Name, Action: action, DryRun: opt.DryRun, Changes: changes,
		Message: fmt.Sprintf("%s %q %s", k.Name, o.Name, verb)}
}
