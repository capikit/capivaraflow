package nodes

import (
	"maps"
	"slices"
	"strings"
)

// Workflows are the settings that name a workflow (also inside a list of
// them, such as the tools of an AI step), with each reference replaced by what
// f gives for it: only the settings that change. given stays as it is.
func Workflows(params []ParamSpec, given map[string]any, f func(ref string) string) map[string]any {
	out := map[string]any{}
	for _, p := range params {
		switch v := given[p.Name].(type) {
		case string:
			if p.Type != TWorkflow || strings.TrimSpace(v) == "" {
				continue
			}
			if to := f(v); to != v {
				out[p.Name] = to
			}
		case []any:
			list := slices.Clone(v)
			for i, e := range list {
				m, ok := e.(map[string]any)
				if !ok || p.Type != TCollection {
					continue
				}
				if to := Workflows(p.Fields, m, f); len(to) > 0 {
					m = maps.Clone(m)
					maps.Copy(m, to)
					list[i], out[p.Name] = m, list
				}
			}
		}
	}
	return out
}
