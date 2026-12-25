package core

import "capivaraflow/internal/domain"

// The answers a webhook gives its calls (trigger.webhook's "respond").
const (
	RespondAuto = "auto"        // with the answer step when there is one, at once otherwise
	RespondNow  = "immediately" // 202, before the run
	RespondLast = "lastNode"    // the last step's items
	RespondStep = "respondNode" // what an "Answer the request" step chooses
)

// AnswerStep is the type of the "Answer the request" step.
const AnswerStep = "core.respond"

// RespondOf says how a webhook answers its calls: as its trigger says or, when
// the trigger leaves it on its own, with the workflow's "Answer the request"
// step if a run from the trigger can get to one, and at once if none can.
// Whoever adds such a step means the call to get its answer; nobody has to
// say so twice.
func RespondOf(g domain.Graph, trigger domain.Node) string {
	if v, _ := trigger.Params["respond"].(string); v != "" && v != RespondAuto {
		return v
	}
	if answers(g, trigger.ID) {
		return RespondStep
	}
	return RespondNow
}

// answers reports whether a run that starts at a step can get to an "Answer
// the request" step.
func answers(g domain.Graph, from string) bool {
	seen := map[string]bool{from: true}
	for next := []string{from}; len(next) > 0; next = next[1:] {
		for _, e := range g.Outgoing(next[0]) {
			n := g.Node(e.Target)
			if n == nil || seen[n.ID] {
				continue
			}
			if n.Type == AnswerStep && !n.Disabled {
				return true
			}
			seen[n.ID] = true
			next = append(next, n.ID)
		}
	}
	return false
}
