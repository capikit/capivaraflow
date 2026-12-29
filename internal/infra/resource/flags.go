package resource

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"capivaraflow/internal/domain"
)

// FlagName is a field's name on the command line: memoryMb is memory-mb.
func FlagName(field string) string {
	var b strings.Builder
	for i, r := range field {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('-')
			}
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// FlagName is the field's name on the command line.
func (f Field) FlagName() string {
	if f.Flag != "" {
		return f.Flag
	}
	return FlagName(f.Name)
}

// Typed is what to write after the field's flag, in one word for the help:
// nothing for a switch.
func (f Field) Typed() string {
	what := map[string]string{"": "string", "map": "KEY=value", "target": "name", "object": "JSON"}[f.Type]
	switch {
	case len(f.Enum) > 0:
		return strings.Join(f.Enum, "|")
	case what == "":
		return f.Type
	case f.Text != "":
		return f.Text + "|" + what
	}
	return what
}

// FieldValue turns what was typed for a field (each occurrence of its flag)
// into the value a spec holds:
//
//	string, int, number, bool  the last occurrence
//	strings                    each occurrence, also split at commas
//	map                        KEY=value per occurrence; for env, a value
//	                           secret:NAME/KEY or config:NAME/KEY reads a
//	                           key of a secret or config
//	object                     JSON, or the text that stands for it (a health
//	                           check's path)
func FieldValue(f Field, typed []string) (any, error) {
	if len(typed) == 0 {
		return nil, nil
	}
	last := typed[len(typed)-1]
	switch f.Type {
	case "string":
		if len(f.Enum) > 0 && last != "" && !contains(f.Enum, last) {
			return nil, domain.Invalid(f.Name, "use one of "+strings.Join(f.Enum, ", "))
		}
		return last, nil
	case "int":
		n, err := strconv.ParseInt(strings.TrimSpace(last), 10, 64)
		if err != nil {
			return nil, domain.Invalid(f.Name, fmt.Sprintf("%q is not a whole number", last))
		}
		return n, nil
	case "number":
		n, err := strconv.ParseFloat(strings.TrimSpace(last), 64)
		if err != nil {
			return nil, domain.Invalid(f.Name, fmt.Sprintf("%q is not a number", last))
		}
		return n, nil
	case "bool":
		if last == "" {
			return true, nil
		}
		b, err := strconv.ParseBool(last)
		if err != nil {
			return nil, domain.Invalid(f.Name, "use true or false")
		}
		return b, nil
	case "strings":
		var out []any
		for _, t := range typed {
			for _, p := range strings.Split(t, ",") {
				if p = strings.TrimSpace(p); p != "" {
					out = append(out, p)
				}
			}
		}
		if out == nil {
			out = []any{}
		}
		return out, nil
	case "map":
		out := map[string]any{}
		for _, t := range typed {
			k, v, ok := strings.Cut(t, "=")
			k = strings.TrimSpace(k)
			if !ok || k == "" {
				return nil, domain.Invalid(f.Name, fmt.Sprintf("%q: write KEY=value", t))
			}
			if f.Name == "env" {
				if ref, ok := envRef(v); ok {
					out[k] = ref
					continue
				}
			}
			out[k] = v
		}
		return out, nil
	case "target":
		// site, /=site with /api=api, or JSON for the rest.
		if !strings.HasPrefix(strings.TrimSpace(last), "{") {
			if !strings.HasPrefix(last, "/") {
				return last, nil
			}
			out := map[string]any{}
			for _, t := range typed {
				path, to, ok := strings.Cut(t, "=")
				if !ok || !strings.HasPrefix(path, "/") || to == "" {
					return nil, domain.Invalid(f.Name, fmt.Sprintf("%q: write a name, or /PATH=name for each path", t))
				}
				out[path] = to
			}
			return out, nil
		}
	}
	var v any
	if err := json.Unmarshal([]byte(last), &v); err != nil {
		if f.Text != "" && last != "" && !strings.ContainsAny(last[:1], `{["`) {
			return last, nil
		}
		return nil, domain.Invalid(f.Name, "write it as JSON, or use a file with -f")
	}
	return v, nil
}

// envRef reads secret:NAME/KEY and config:NAME/KEY.
func envRef(v string) (map[string]any, bool) {
	for _, src := range []string{"secret", "config"} {
		rest, ok := strings.CutPrefix(v, src+":")
		if !ok {
			continue
		}
		name, key, ok := strings.Cut(rest, "/")
		if !ok || name == "" || key == "" {
			return nil, false
		}
		return map[string]any{src: name, "key": key}, true
	}
	return nil, false
}

// SetPath sets a value at a dotted path (health.readiness.path) in a spec
// change, for what has no flag of its own: --set health.readiness.path=/up.
// The value is read as JSON when it is valid JSON, as text otherwise.
func SetPath(spec map[string]any, assignment string) error {
	path, raw, ok := strings.Cut(assignment, "=")
	if !ok || strings.TrimSpace(path) == "" {
		return domain.Invalid("set", fmt.Sprintf("%q: write field.sub=value", assignment))
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		v = raw
	}
	parts := strings.Split(strings.TrimSpace(path), ".")
	m := spec
	for _, p := range parts[:len(parts)-1] {
		next, ok := m[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[p] = next
		}
		m = next
	}
	m[parts[len(parts)-1]] = v
	return nil
}

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}
