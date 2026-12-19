package nodes

import "fmt"

// retired lists step types that capivaraflow once had and took out of the
// core. Workflows saved with them still load, open, export and delete; the
// step itself fails with a clear message when it runs, and a workflow that
// still holds one cannot be published until the step is replaced or removed.
var retired = map[string]bool{
	"media.speech":  true,
	"media.image":   true,
	"media.align":   true,
	"media.video":   true,
	"media.animate": true,
}

// Retired reports whether typ is a step type taken out of capivaraflow.
func Retired(typ string) bool { return retired[typ] }

// UnknownType is the error for a step type the registry does not hold: a
// retired type says it is no longer part of capivaraflow, any other type
// (a typo, an uninstalled module) is unknown.
func UnknownType(typ string) error {
	if Retired(typ) {
		return fmt.Errorf("step type %s is no longer part of capivaraflow; replace or remove this step", typ)
	}
	return fmt.Errorf("unknown node type %q", typ)
}
