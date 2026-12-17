package room

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// WorkflowSummarizer describes a workflow for the agents of its room.
type WorkflowSummarizer interface {
	Summary(ctx context.Context, workspaceID, workflowID string) (string, error)
}

// GraphSummary summarises a workflow from its draft graph: its name and
// each step with its type and a one-line purpose, after the registry has
// removed every secret value (RedactGraph).
type GraphSummary struct {
	Store interface {
		Workflow(ctx context.Context, workspaceID, id string) (domain.Workflow, error)
	}
	Registry *nodes.Registry
}

// summaryMax bounds the summary so a large workflow does not crowd out
// the discussion.
const summaryMax = 6000

// Summary is the compact, read-only description of a workflow.
func (g GraphSummary) Summary(ctx context.Context, workspaceID, workflowID string) (string, error) {
	wf, err := g.Store.Workflow(ctx, workspaceID, workflowID)
	if err != nil {
		return "", err
	}
	graph := wf.Graph
	if g.Registry != nil {
		graph = g.Registry.RedactGraph(graph)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Workflow %q", wf.Name)
	if d := oneLine(wf.Description, 200); d != "" {
		fmt.Fprintf(&b, ": %s", d)
	}
	fmt.Fprintf(&b, "\nSteps (%d):\n", len(graph.Nodes))
	for _, n := range graph.Nodes {
		purpose := oneLine(n.Notes, 160)
		if purpose == "" && g.Registry != nil {
			if node, ok := g.Registry.Get(n.Type); ok {
				purpose = oneLine(node.Descriptor().Description, 160)
			}
		}
		line := fmt.Sprintf("- %s (%s)", n.Name, n.Type)
		if purpose != "" {
			line += ": " + purpose
		}
		if n.Disabled {
			line += " [disabled]"
		}
		if len(n.Params) > 0 {
			if raw, err := json.Marshal(n.Params); err == nil {
				line += " settings: " + oneLine(string(raw), 160)
			}
		}
		if b.Len()+len(line) > summaryMax {
			b.WriteString("- … more steps\n")
			break
		}
		b.WriteString(line + "\n")
	}
	return b.String(), nil
}
