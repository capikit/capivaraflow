package domain

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// WorkspaceContents is what a workspace holds, counted, and what is at work
// in it now.
type WorkspaceContents struct {
	Projects    int   `json:"projects"`
	Workflows   int   `json:"workflows"`
	Active      int   `json:"active"` // of the workflows, those that are on
	Tables      int   `json:"tables"`
	Rows        int64 `json:"rows"` // of all the tables
	Apps        int   `json:"apps"`
	Connections int   `json:"connections"`
	Providers   int   `json:"providers"`
	Rooms       int   `json:"rooms"`
	Pictures    int   `json:"pictures"`
	Members     int   `json:"members"`
	// Infra counts the infrastructure by kind (container, domain...).
	Infra map[string]int `json:"infra"`
	// Runs are the executions that have not ended (running, waiting for an
	// answer or a date, queued); Answers, what the assistant and the agents of
	// rooms are answering.
	Runs    int `json:"runs"`
	Answers int `json:"answers"`
	// Manifests is how many files of the server's manifests folder are applied
	// to this workspace.
	Manifests int `json:"manifests"`
}

// InUse says what has to be done before the workspace can be deleted; empty
// when nothing has to.
func (c WorkspaceContents) InUse() string {
	var todo []string
	if len(c.Infra) > 0 {
		var kinds []string
		for _, k := range slices.Sorted(maps.Keys(c.Infra)) {
			kinds = append(kinds, count(c.Infra[k], k))
		}
		todo = append(todo, "delete its infrastructure ("+strings.Join(kinds, ", ")+")")
	}
	if c.Runs > 0 {
		todo = append(todo, "wait for "+count(c.Runs, "execution")+" to end, or stop them")
	}
	if c.Answers > 0 {
		todo = append(todo, "wait for the assistant to finish answering")
	}
	if c.Manifests > 0 {
		todo = append(todo, "take "+count(c.Manifests, "file")+" of it out of the server's manifests folder")
	}
	return strings.Join(todo, "; ")
}

func count(n int, what string) string {
	if n != 1 && !strings.HasSuffix(what, "s") {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

// WorkspaceInUse is why a workspace was not deleted: something in it is at
// work, or has a way of its own to be deleted.
type WorkspaceInUse struct{ Contents WorkspaceContents }

func (e *WorkspaceInUse) Error() string {
	return "the workspace cannot be deleted yet. First: " + e.Contents.InUse()
}

// Unwrap lets errors.Is(err, ErrConflict) match.
func (e *WorkspaceInUse) Unwrap() error { return ErrConflict }
