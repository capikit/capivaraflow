package nodes

import (
	"fmt"

	"capivaraflow/internal/domain"
)

// SecretPlaceholder stands for the value of a secret step parameter (one
// whose ParamSpec says Secret, such as a webhook's secret) on every way a
// workflow is read: the API, the YAML export, MCP, the assistant, live
// events and the execution history. Writing it back keeps the stored value.
// Connections show their secret fields with the same mark.
const SecretPlaceholder = "••••••••"

// secretParams lists the secret top-level parameters of a node type.
func (r *Registry) secretParams(typ string) []string {
	n, ok := r.Get(typ)
	if !ok {
		return nil
	}
	var out []string
	for _, p := range n.Descriptor().Params {
		if p.Secret {
			out = append(out, p.Name)
		}
	}
	return out
}

// isSet says whether a parameter holds a value worth hiding.
func isSet(v any, ok bool) bool {
	return ok && v != nil && v != ""
}

// RedactGraph returns a copy of g in which every secret step parameter that
// holds a value shows SecretPlaceholder instead. g itself is not changed.
func (r *Registry) RedactGraph(g domain.Graph) domain.Graph {
	if r == nil || !r.hasSecrets(g) {
		return g
	}
	out := g.Clone()
	for i := range out.Nodes {
		n := &out.Nodes[i]
		for _, name := range r.secretParams(n.Type) {
			if v, ok := n.Params[name]; isSet(v, ok) {
				n.Params[name] = SecretPlaceholder
			}
		}
	}
	return out
}

func (r *Registry) hasSecrets(g domain.Graph) bool {
	for _, n := range g.Nodes {
		for _, name := range r.secretParams(n.Type) {
			if v, ok := n.Params[name]; isSet(v, ok) {
				return true
			}
		}
	}
	return false
}

// KeepSecrets puts the stored value back wherever next still holds
// SecretPlaceholder in a secret step parameter: the same step of old (same
// id and type) gives its value. Any other value is taken as written: a new
// one replaces the secret and an empty one (or none) clears it. A
// placeholder with nothing to keep (a new or copied step) is refused, since
// storing the mark itself would silently replace the secret.
func (r *Registry) KeepSecrets(next *domain.Graph, old *domain.Graph) error {
	if r == nil || next == nil {
		return nil
	}
	for i := range next.Nodes {
		n := &next.Nodes[i]
		for _, name := range r.secretParams(n.Type) {
			if v, _ := n.Params[name].(string); v != SecretPlaceholder {
				continue
			}
			var prev *domain.Node
			if old != nil {
				for j := range old.Nodes {
					if old.Nodes[j].ID == n.ID && old.Nodes[j].Type == n.Type {
						prev = &old.Nodes[j]
						break
					}
				}
			}
			var kept any
			if prev != nil {
				kept = prev.Params[name]
			}
			if kept == nil || kept == "" || kept == SecretPlaceholder {
				return domain.Invalid(name, fmt.Sprintf("step %q: %s holds the hidden mark of a secret, and this step has no saved secret to keep; type the value", n.Name, name))
			}
			n.Params[name] = kept
		}
	}
	return nil
}
