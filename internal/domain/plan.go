package domain

import "fmt"

// PlanStep is what one step of a check run would do.
type PlanStep struct {
	NodeID   string `json:"nodeId"`
	NodeName string `json:"nodeName"`
	// Status: "change" (it would change something), "none" (everything is
	// already as asked), "skipped" (it cannot tell; it was not run) or
	// "error" (the check itself failed).
	Status    string       `json:"status"`
	Changes   []PlanChange `json:"changes,omitempty"`
	Unchanged int          `json:"unchanged,omitempty"`
	Error     string       `json:"error,omitempty"`
}

// PlanChange is one thing a step would change.
type PlanChange struct {
	Action string `json:"action"`           // created, recreated, removed, ...
	Target string `json:"target,omitempty"` // what: a container, an application, a table
	Detail string `json:"detail,omitempty"`
}

// PlanOf reads the plan from a check run's steps. Steps that honour check
// mode put "changed" and "action" on the items they return (the same
// contract as a real run); the target is the item's name, image, table or
// job.
func PlanOf(ex Execution) []PlanStep {
	if !ex.Check {
		return nil
	}
	out := []PlanStep{}
	for _, r := range ex.NodeRuns {
		if r.Check == "" && r.Status != StatusError {
			continue
		}
		st := PlanStep{NodeID: r.NodeID, NodeName: r.NodeName, Status: "none"}
		switch {
		case r.Status == StatusError:
			st.Status, st.Error = "error", r.Error
		case r.Check == CheckSkipped:
			st.Status = "skipped"
		default:
			for _, items := range r.Output {
				for _, it := range items {
					if it["changed"] != true {
						st.Unchanged++
						continue
					}
					c := PlanChange{Action: fmt.Sprint(it["action"])}
					for _, k := range []string{"name", "image", "table", "job", "url"} {
						if v, ok := it[k].(string); ok && v != "" {
							c.Target = v
							break
						}
					}
					c.Detail, _ = it["detail"].(string)
					st.Changes = append(st.Changes, c)
				}
			}
			if len(st.Changes) > 0 {
				st.Status = "change"
			}
		}
		out = append(out, st)
	}
	return out
}
