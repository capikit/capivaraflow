// Package docs holds capivaraflow's documentation pages, shipped inside the
// binary so the assistant describes the product from what is written here
// and not from memory.
package docs

import "embed"

// Pages are the Markdown pages of this folder.
//
//go:embed *.md
var Pages embed.FS
