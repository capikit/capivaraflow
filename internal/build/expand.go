package build

import "strings"

// Expand replaces $NAME, ${NAME}, ${NAME:-default} and ${NAME:+alt} with
// values from vars; \$ keeps a dollar sign. Used for every instruction
// but RUN, CMD and ENTRYPOINT, whose shell does its own expansion.
func Expand(s string, vars map[string]string) string {
	if !strings.Contains(s, "$") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) && s[i+1] == '$' {
			b.WriteByte('$')
			i++
			continue
		}
		if c != '$' || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		if s[i+1] == '{' {
			end := strings.IndexByte(s[i:], '}')
			if end < 0 {
				b.WriteString(s[i:])
				break
			}
			expr := s[i+2 : i+end]
			i += end
			name, mod := expr, ""
			if k := strings.Index(expr, ":"); k >= 0 {
				name, mod = expr[:k], expr[k:]
			}
			v, ok := vars[name]
			switch {
			case strings.HasPrefix(mod, ":-"):
				if !ok || v == "" {
					v = Expand(mod[2:], vars)
				}
			case strings.HasPrefix(mod, ":+"):
				if ok && v != "" {
					v = Expand(mod[2:], vars)
				} else {
					v = ""
				}
			}
			b.WriteString(v)
			continue
		}
		j := i + 1
		for j < len(s) && (s[j] == '_' || ('a' <= s[j] && s[j] <= 'z') || ('A' <= s[j] && s[j] <= 'Z') || ('0' <= s[j] && s[j] <= '9')) {
			j++
		}
		if j == i+1 {
			b.WriteByte(c)
			continue
		}
		b.WriteString(vars[s[i+1:j]])
		i = j - 1
	}
	return b.String()
}
