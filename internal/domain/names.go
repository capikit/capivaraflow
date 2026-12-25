package domain

import (
	"fmt"
	"strings"
)

// Names finds things of one kind by their name or id. People, files and the
// assistant say the name; what is stored is the id, which a new name does not
// break.
type Names struct {
	What string // "workflow", for the errors
	name map[string]string
	ids  map[string][]string // by the name, whatever its capitals
}

// Add tells of one more.
func (n *Names) Add(id, name string) {
	if n.name == nil {
		n.name, n.ids = map[string]string{}, map[string][]string{}
	}
	key := nameKey(name)
	n.name[id], n.ids[key] = name, append(n.ids[key], id)
}

func nameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// ID is the id of the one with this id or name.
func (n Names) ID(ref string) (string, error) {
	if _, ok := n.name[strings.TrimSpace(ref)]; ok {
		return strings.TrimSpace(ref), nil
	}
	switch ids := n.ids[nameKey(ref)]; len(ids) {
	case 0:
		return "", fmt.Errorf("there is no %s named %q", n.What, ref)
	case 1:
		return ids[0], nil
	default:
		return "", fmt.Errorf("%d %ss are named %q; use the id", len(ids), n.What, ref)
	}
}

// OrSame is the id of the one named, or ref as it came when none is.
func (n Names) OrSame(ref string) string {
	if id, err := n.ID(ref); err == nil {
		return id
	}
	return ref
}

// Name is the name of an id, or the id when its name would not find it back.
func (n Names) Name(id string) string {
	name, ok := n.name[id]
	if back, err := n.ID(name); !ok || err != nil || back != id {
		return id
	}
	return name
}
