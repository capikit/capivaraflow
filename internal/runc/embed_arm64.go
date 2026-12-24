package runc

import "embed"

// The empty none.arm64 lets a checkout without the binary build (and say so
// when the engine starts).
//
//go:embed bin/*.arm64*
var binary embed.FS
