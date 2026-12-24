//go:build upstream

// Package upstream only names the runc release this build embeds, in a go.mod
// of its own, where Dependabot sees it and proposes the next one (as k3s does).
// Nothing here is compiled into capivaraflow.
package upstream

import _ "github.com/opencontainers/runc/types"
