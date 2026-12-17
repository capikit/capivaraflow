package scheduler

import "capivaraflow/internal/netguard"

// The tests' servers listen on loopback, which the outbound guard refuses
// in production; only these tests open it.
func init() { netguard.AllowLoopbackForTests() }
