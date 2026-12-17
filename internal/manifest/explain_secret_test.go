package manifest

import (
	"strings"
	"testing"

	"capivaraflow/internal/nodes"
)

// The reference names the same mark the export writes.
func TestReferenceNamesSecretPlaceholder(t *testing.T) {
	if !strings.Contains(Reference, nodes.SecretPlaceholder) {
		t.Fatal("the workflow reference does not show the secret mark")
	}
}
