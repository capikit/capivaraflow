// Package official names the official modules (this folder). The modules
// themselves are not part of the program: servers download them.
package official

import _ "embed"

// Versions is versions.json: every version of every official module.
//
//go:embed versions.json
var Versions []byte

// Older are the names official modules answer to from before they were
// modules (slack.webhook is a step of slack-app), so no other may take them.
var Older = []string{"discord", "slack"}
