//go:build !amd64 && !arm64

package runc

import "embed"

// binary is empty: runc comes for amd64 and arm64.
var binary embed.FS
