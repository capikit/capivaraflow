package manifest

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"capivaraflow/internal/nodes"
)

var (
	// keyName matches the headers and the parts of an address that carry a
	// key: Authorization, X-Api-Key, access_token, ?key=.
	keyName = regexp.MustCompile(`(?i)^(proxy-)?authorization$|^(cookie|auth|key|sig)$|(^|[-_])(token|secret|password|passwd|signature)$|(api|access|subscription|secret|private)[-_]?key$|(access|auth|api|client)(token|secret)$`)
	// addressQuery finds the name=value parts of an address, addressPassword
	// the password in front of its host.
	addressQuery    = regexp.MustCompile(`[?&]([^=&#{}\s]+)=([^&#\s]+)`)
	addressPassword = regexp.MustCompile(`://[^/@\s]*:([^/@\s]+)@`)
)

// TypedKeys says which steps have what looks like a key typed in a header or
// in an address. A file holds those as they were typed, while the secrets of
// a connection stay on the server.
func (m *Workflow) TypedKeys() []string {
	var out []string
	for _, s := range m.Steps {
		for _, name := range slices.Sorted(maps.Keys(s.With)) {
			for _, where := range typedKeys(name, s.With[name]) {
				out = append(out, fmt.Sprintf("step %q, %s", s.Name, where))
			}
		}
	}
	return out
}

func typedKeys(setting string, v any) (out []string) {
	if text, ok := v.(string); ok && strings.Contains(text, "://") {
		if m := addressPassword.FindStringSubmatch(text); m != nil && typed(m[1]) {
			out = append(out, setting+": the password in the address")
		}
		for _, m := range addressQuery.FindAllStringSubmatch(text, -1) {
			if keyName.MatchString(m[1]) && typed(m[2]) {
				out = append(out, fmt.Sprintf("%s: %s in the address", setting, m[1]))
			}
		}
		return out
	}
	if setting != "headers" && setting != "query" && setting != "cookies" {
		return nil
	}
	pairs, _ := v.(map[string]any)
	if list, ok := v.([]any); ok { // the other way to write pairs: {name, value}
		pairs = map[string]any{}
		for _, x := range list {
			if p, ok := x.(map[string]any); ok {
				pairs[fmt.Sprint(p["name"])] = p["value"]
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(pairs)) {
		if text, ok := pairs[name].(string); ok && keyName.MatchString(strings.TrimSpace(name)) && typed(text) {
			out = append(out, setting+": "+name)
		}
	}
	return out
}

// typed says whether a value is written out: not an expression, which reads
// it from somewhere else, nor the mark of a secret that stays on the server.
func typed(v string) bool {
	return strings.TrimSpace(v) != "" && !strings.Contains(v, "{{") && v != nodes.SecretPlaceholder
}
