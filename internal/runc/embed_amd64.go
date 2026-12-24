package runc

import "embed"

// The empty none.amd64 lets a checkout without the binary build (and say so
// when the engine starts).
//
//go:embed bin/*.amd64*
var binary embed.FS
