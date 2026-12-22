package engine

import (
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/nodes"
)

// SetMaxStepFrame changes the size above which a step stays in the server;
// it returns what puts the old value back.
func SetMaxStepFrame(n int) func() {
	old := maxStepFrame
	maxStepFrame = n
	return func() { maxStepFrame = old }
}

// RegisterForTest adds step types to the engine's registry.
func RegisterForTest(e *Engine, n ...nodes.Node) { e.reg.Register(n...) }

// VaultForTest is the vault the engine opens connections with.
func VaultForTest(e *Engine) *crypto.Vault { return e.vault }
