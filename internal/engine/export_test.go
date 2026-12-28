package engine

import (
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/nodes"
	"time"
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

// SetWorkerBackWaitForTest shortens the wait for a worker process to come
// back; the returned function puts it back.
func SetWorkerBackWaitForTest(d time.Duration) func() {
	old := workerBackWait
	workerBackWait = d
	return func() { workerBackWait = old }
}

// SetWorkerStartWait changes how long steps wait for a worker process that
// is starting.
func SetWorkerStartWait(d time.Duration) func() {
	old := workerStartWait
	workerStartWait = d
	return func() { workerStartWait = old }
}

// SetMaxKept changes how much of a paused run may be kept; the returned
// function puts it back.
func SetMaxKept(n int) func() {
	old := maxKept
	maxKept = n
	return func() { maxKept = old }
}
