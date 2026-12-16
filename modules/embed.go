// Package official holds the node modules that come with capivaraflow: one
// folder per module (module.yaml and its scripts), embedded in the binary.
// See docs/modules.md.
package official

import "embed"

// FS has one folder per module.
//
//go:embed */module.yaml */*.js
var FS embed.FS
