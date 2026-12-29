package build

import (
	"bufio"
	"bytes"
	"fmt"
	"strings"
	"unicode"

	"capivaraflow/internal/signals"
)

var known = map[string]bool{"FROM": true, "RUN": true, "COPY": true, "ADD": true, "ENV": true, "WORKDIR": true, "USER": true,
	"CMD": true, "ENTRYPOINT": true, "EXPOSE": true, "LABEL": true, "ARG": true, "SHELL": true, "STOPSIGNAL": true,
	"VOLUME": true, "HEALTHCHECK": true, "MAINTAINER": true, "ONBUILD": true}

// ParseDockerfile reads a Dockerfile. Supported: every instruction except
// ONBUILD; HEALTHCHECK and VOLUME are accepted and ignored (capivaraflow's
// applications declare their own health checks and volumes).
func ParseDockerfile(src []byte) (Plan, error) {
	lines, err := logicalLines(src)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Args: map[string]string{}}
	for _, l := range lines {
		op, rest := splitOp(l.text)
		op = strings.ToUpper(op)
		if !known[op] {
			return p, fmt.Errorf("line %d: unknown instruction %q", l.n, op)
		}
		st := Step{Op: op, Line: l.n, Text: strings.TrimSpace(l.text)}
		if op == "ONBUILD" {
			return p, fmt.Errorf("line %d: ONBUILD is not supported", l.n)
		}
		if op == "MAINTAINER" || op == "HEALTHCHECK" {
			continue
		}
		rest, st.Flags = takeFlags(rest)
		if op == "FROM" {
			f := strings.Fields(rest)
			if len(f) == 0 {
				return p, fmt.Errorf("line %d: FROM needs an image", l.n)
			}
			s := Stage{From: f[0], Line: l.n}
			if len(f) == 3 && strings.EqualFold(f[1], "AS") {
				s.Name = f[2]
			} else if len(f) != 1 {
				return p, fmt.Errorf("line %d: FROM image [AS name]", l.n)
			}
			p.Stages = append(p.Stages, s)
			continue
		}
		if len(p.Stages) == 0 {
			if op != "ARG" {
				return p, fmt.Errorf("line %d: %s before FROM", l.n, op)
			}
			for _, kv := range parsePairs(rest, true) {
				p.Args[kv[0]] = kv[1]
			}
			continue
		}
		switch op {
		case "ENV", "LABEL":
			st.Pairs = parsePairs(rest, false)
			if len(st.Pairs) == 0 {
				return p, fmt.Errorf("line %d: %s needs key=value", l.n, op)
			}
		case "ARG":
			st.Pairs = parsePairs(rest, true)
		case "RUN", "CMD", "ENTRYPOINT", "SHELL", "COPY", "ADD", "VOLUME", "EXPOSE":
			if a, ok := parseExec(rest); ok {
				st.Args, st.Exec = a, true
			} else if op == "COPY" || op == "ADD" || op == "VOLUME" || op == "EXPOSE" {
				st.Args = strings.Fields(rest)
			} else {
				st.Args = []string{rest}
			}
			if op == "SHELL" && !st.Exec {
				return p, fmt.Errorf("line %d: SHELL needs the JSON form", l.n)
			}
			if (op == "COPY" || op == "ADD") && len(l.heredocs) > 0 {
				st.Inline = map[string]string{}
				for _, h := range l.heredocs {
					st.Inline[h.name] = h.body
				}
			}
			if op == "RUN" && len(l.heredocs) > 0 {
				st.Args = []string{runHeredoc(rest, l.heredocs)}
			}
			if (op == "COPY" || op == "ADD") && len(st.Args)+len(st.Inline) < 2 {
				return p, fmt.Errorf("line %d: %s needs a source and a destination", l.n, op)
			}
			if op == "ADD" {
				for _, src := range st.Args[:max(len(st.Args)-1, 0)] {
					if strings.Contains(src, "://") || strings.HasPrefix(src, "git@") {
						return p, fmt.Errorf("line %d: ADD takes files of the build's folder, not an address: fetch %s in a RUN", l.n, src)
					}
				}
			}
		default: // WORKDIR USER STOPSIGNAL
			st.Args = []string{strings.TrimSpace(rest)}
			if st.Args[0] == "" {
				return p, fmt.Errorf("line %d: %s needs a value", l.n, op)
			}
			if op == "STOPSIGNAL" && !strings.Contains(st.Args[0], "$") {
				if _, err := signals.Parse(st.Args[0]); err != nil {
					return p, fmt.Errorf("line %d: STOPSIGNAL: %w", l.n, err)
				}
			}
		}
		last := &p.Stages[len(p.Stages)-1]
		last.Steps = append(last.Steps, st)
	}
	if len(p.Stages) == 0 {
		return p, fmt.Errorf("no FROM")
	}
	return p, nil
}

type heredoc struct{ name, body string }

type logical struct {
	n        int
	text     string
	heredocs []heredoc
}

// logicalLines joins continued lines, drops comments and reads heredocs.
func logicalLines(src []byte) ([]logical, error) {
	sc := bufio.NewScanner(bytes.NewReader(src))
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	var out []logical
	var cur *logical
	n := 0
	for sc.Scan() {
		n++
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if cur == nil {
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			cur = &logical{n: n}
		} else if strings.HasPrefix(trimmed, "#") {
			continue // comments inside a continued instruction
		}
		if strings.HasSuffix(line, "\\") {
			cur.text += strings.TrimSuffix(line, "\\") + " "
			continue
		}
		cur.text += line
		// Heredocs: <<EOF, <<-EOF, <<"EOF", <<'EOF'.
		for _, name := range heredocNames(cur.text) {
			var body strings.Builder
			strip := strings.Contains(cur.text, "<<-"+name) || strings.Contains(cur.text, "<<-\""+name) || strings.Contains(cur.text, "<<-'"+name)
			found := false
			for sc.Scan() {
				n++
				l := sc.Text()
				if strip {
					l = strings.TrimLeft(l, "\t")
				}
				if l == name {
					found = true
					break
				}
				body.WriteString(l + "\n")
			}
			if !found {
				return nil, fmt.Errorf("line %d: heredoc %s is not closed", cur.n, name)
			}
			cur.heredocs = append(cur.heredocs, heredoc{name, body.String()})
		}
		out = append(out, *cur)
		cur = nil
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out, sc.Err()
}

func heredocNames(s string) []string {
	var names []string
	for i := 0; i+2 < len(s); i++ {
		if s[i] != '<' || s[i+1] != '<' || (i > 0 && s[i-1] == '<') {
			continue
		}
		j := i + 2
		if j < len(s) && s[j] == '-' {
			j++
		}
		q := byte(0)
		if j < len(s) && (s[j] == '"' || s[j] == '\'') {
			q = s[j]
			j++
		}
		k := j
		for k < len(s) && (unicode.IsLetter(rune(s[k])) || unicode.IsDigit(rune(s[k])) || s[k] == '_') {
			k++
		}
		if k > j && (q == 0 || (k < len(s) && s[k] == q)) {
			names = append(names, s[j:k])
		}
		i = k
	}
	return names
}

// runHeredoc turns RUN with heredocs into one shell script: "RUN <<EOF"
// runs the body; otherwise the shell reads the heredocs itself.
func runHeredoc(cmd string, hs []heredoc) string {
	c := strings.TrimSpace(cmd)
	if len(hs) == 1 && strings.HasPrefix(c, "<<") && len(heredocNames(c)) == 1 && strings.Count(c, " ") == 0 {
		return hs[0].body
	}
	var b strings.Builder
	b.WriteString(cmd + "\n")
	for _, h := range hs {
		b.WriteString(h.body + h.name + "\n")
	}
	return b.String()
}

func splitOp(s string) (string, string) {
	s = strings.TrimSpace(s)
	i := strings.IndexFunc(s, unicode.IsSpace)
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimSpace(s[i:])
}

// takeFlags removes leading --name=value flags.
func takeFlags(s string) (string, map[string]string) {
	flags := map[string]string{}
	for {
		s = strings.TrimSpace(s)
		if !strings.HasPrefix(s, "--") {
			return s, flags
		}
		end := strings.IndexFunc(s, unicode.IsSpace)
		if end < 0 {
			end = len(s)
		}
		k, v, _ := strings.Cut(s[2:end], "=")
		if old, ok := flags[k]; ok && k == "mount" {
			v = old + " " + v // several --mount flags
		}
		flags[k] = v
		s = s[end:]
	}
}

// parsePairs reads key=value pairs (quotes allowed). ENV and LABEL also
// accept the old "key value" form; ARG accepts a bare name.
func parsePairs(s string, arg bool) [][2]string {
	words := shellWords(s)
	if len(words) == 0 {
		return nil
	}
	if !strings.Contains(words[0], "=") && !arg && len(words) > 1 {
		_, rest := splitOp(s)
		return [][2]string{{words[0], unquote(rest)}}
	}
	var out [][2]string
	for _, w := range words {
		k, v, _ := strings.Cut(w, "=")
		out = append(out, [2]string{k, v})
	}
	return out
}

// shellWords splits on spaces outside quotes and removes the quotes.
func shellWords(s string) []string {
	var out []string
	var cur strings.Builder
	in := false
	var q rune
	for _, r := range s {
		switch {
		case q != 0:
			if r == q {
				q = 0
			} else {
				cur.WriteRune(r)
			}
			in = true
		case r == '"' || r == '\'':
			q, in = r, true
		case unicode.IsSpace(r):
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}
