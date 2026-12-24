package desk

import (
	"fmt"
	"strings"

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
	// Filled is what the template of a new container wrote, one thing each.
	Filled []Filled `json:"filled,omitempty"`
	// MadeSecret is the secret made for a template's container: a change of
	// its own, for the activity log.
	MadeSecret string `json:"-"`
	// Domains lead to the container that is deleted: they stay, and answer
	// nothing until told where to lead.
	Domains []string `json:"domains,omitempty"`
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

// Filled is one thing a template wrote: image, port, volume (what is kept)
// or secret (where its password is).
type Filled struct {
	What  string `json:"what"`
	Value string `json:"value"`
}

func (f Filled) String() string {
	switch f.What {
	case "volume":
		return "keeps " + f.Value
	case "secret":
		return "password in the secret " + f.Value
	}
	return f.What + " " + f.Value
}

// LeadNowhere warns that these domains lead to something that goes away.
func LeadNowhere(domains []string) string {
	verb := "leads"
	if len(domains) > 1 {
		verb = "lead"
	}
	return fmt.Sprintf("%s %s to it, and will answer nothing until told where to lead", strings.Join(domains, ", "), verb)
}
