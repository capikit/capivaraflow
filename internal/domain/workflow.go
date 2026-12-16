package domain

import (
	"encoding/json"
	"fmt"
	"time"
)

// Workflow is an automation graph. Graph is the editable draft; the published
// version (if any) is the one that triggers run.
type Workflow struct {
	ID                 string  `json:"id"`
	WorkspaceID        string  `json:"workspaceId"`
	ProjectID          string  `json:"projectId"`
	FolderID           string  `json:"folderId"`
	Name               string  `json:"name"`
	Description        string  `json:"description"`
	Graph              Graph   `json:"graph"`
	Revision           int     `json:"revision"`
	Active             bool    `json:"active"`
	PublishedVersionID *string `json:"publishedVersionId"`
	// PublishedRevision is the draft's Revision when it was last published:
	// a different Revision means there are changes not published yet.
	PublishedRevision int `json:"publishedRevision"`
	// ErrorWorkflowID names the workflow called (at its trigger.error step)
	// when a run of this one fails; empty: none.
	ErrorWorkflowID string    `json:"errorWorkflowId"`
	CreatedBy       string    `json:"createdBy"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// WorkflowVersion is an immutable published snapshot of a graph.
type WorkflowVersion struct {
	ID         string    `json:"id"`
	WorkflowID string    `json:"workflowId"`
	Number     int       `json:"number"`
	Graph      Graph     `json:"graph"`
	Message    string    `json:"message"`
	CreatedBy  string    `json:"createdBy"`
	CreatedAt  time.Time `json:"createdAt"`
}

// Graph is the set of nodes and the connections between them.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
	// Notes are annotations on the canvas, drawn behind the steps. They never
	// run; people use them to explain a workflow or to frame its parts.
	Notes []Note `json:"notes,omitempty"`
}

// Note is a resizable annotation on the canvas (Markdown text).
type Note struct {
	ID       string   `json:"id"`
	Text     string   `json:"text"`
	Position Position `json:"position"`
	Width    float64  `json:"width"`
	Height   float64  `json:"height"`
	Color    string   `json:"color,omitempty"`
	// Around lists the ids of the steps the note frames: the automatic
	// layout keeps them together and fits the note around them. Notes saved
	// before it existed have none.
	Around []string `json:"around,omitempty"`
}

// NoteColors are the tints a note can take ("" is the default, yellow).
var NoteColors = []string{"yellow", "blue", "green", "pink", "purple", "gray"}

// Note returns the note with the given id, or nil.
func (g *Graph) Note(id string) *Note {
	for i := range g.Notes {
		if g.Notes[i].ID == id {
			return &g.Notes[i]
		}
	}
	return nil
}

// Position places a node on the canvas.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Node is one block of a workflow.
type Node struct {
	ID         string           `json:"id"`
	Type       string           `json:"type"`
	Name       string           `json:"name"`
	Params     map[string]any   `json:"params"`
	Position   Position         `json:"position"`
	Disabled   bool             `json:"disabled,omitempty"`
	Notes      string           `json:"notes,omitempty"`
	Credential string           `json:"credential,omitempty"` // credential id
	PinnedData []map[string]any `json:"pinnedData,omitempty"`
	// RetryOnFail / ContinueOnFail control error handling for the node.
	RetryOnFail    int  `json:"retryOnFail,omitempty"`
	ContinueOnFail bool `json:"continueOnFail,omitempty"`
}

// Edge connects an output port of a node to an input port of another.
type Edge struct {
	ID         string `json:"id"`
	Source     string `json:"source"`
	SourcePort string `json:"sourcePort"`
	Target     string `json:"target"`
	TargetPort string `json:"targetPort"`
}

// Clone returns a deep copy of the graph.
func (g Graph) Clone() Graph {
	b, _ := json.Marshal(g)
	var out Graph
	_ = json.Unmarshal(b, &out)
	if out.Nodes == nil {
		out.Nodes = []Node{}
	}
	if out.Edges == nil {
		out.Edges = []Edge{}
	}
	return out
}

// Node returns the node with the given id or name.
func (g *Graph) Node(idOrName string) *Node {
	for i := range g.Nodes {
		if g.Nodes[i].ID == idOrName {
			return &g.Nodes[i]
		}
	}
	for i := range g.Nodes {
		if g.Nodes[i].Name == idOrName {
			return &g.Nodes[i]
		}
	}
	return nil
}

// Incoming returns edges that end at node id.
func (g *Graph) Incoming(id string) []Edge {
	var out []Edge
	for _, e := range g.Edges {
		if e.Target == id {
			out = append(out, e)
		}
	}
	return out
}

// Outgoing returns edges that start at node id.
func (g *Graph) Outgoing(id string) []Edge {
	var out []Edge
	for _, e := range g.Edges {
		if e.Source == id {
			out = append(out, e)
		}
	}
	return out
}

// Validate checks structural integrity: unique ids and names, valid edges and
// no cycles.
func (g *Graph) Validate() error {
	ids := map[string]bool{}
	names := map[string]bool{}
	for _, n := range g.Nodes {
		if n.ID == "" || n.Type == "" {
			return Invalid("nodes", "every node needs an id and a type")
		}
		if ids[n.ID] {
			return Invalid("nodes", fmt.Sprintf("duplicate node id %q", n.ID))
		}
		if names[n.Name] {
			return Invalid("nodes", fmt.Sprintf("duplicate node name %q", n.Name))
		}
		ids[n.ID], names[n.Name] = true, true
	}
	for _, e := range g.Edges {
		if !ids[e.Source] || !ids[e.Target] {
			return Invalid("edges", fmt.Sprintf("edge %s references a missing node", e.ID))
		}
		if e.Source == e.Target {
			return Invalid("edges", "a node cannot connect to itself")
		}
	}
	if _, err := g.TopoOrder(); err != nil {
		return err
	}
	return nil
}

// TopoOrder returns node ids in topological order or an error on cycles.
func (g *Graph) TopoOrder() ([]string, error) {
	indeg := map[string]int{}
	for _, n := range g.Nodes {
		indeg[n.ID] = 0
	}
	for _, e := range g.Edges {
		indeg[e.Target]++
	}
	var queue, order []string
	for _, n := range g.Nodes {
		if indeg[n.ID] == 0 {
			queue = append(queue, n.ID)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, id)
		for _, e := range g.Outgoing(id) {
			indeg[e.Target]--
			if indeg[e.Target] == 0 {
				queue = append(queue, e.Target)
			}
		}
	}
	if len(order) != len(g.Nodes) {
		return nil, Invalid("edges", "the workflow contains a cycle")
	}
	return order, nil
}
