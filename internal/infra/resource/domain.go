package resource

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// DomainSpec: an address on the internet, where it leads and who may come
// in. Its name is the address: shop.example.com, or *.example.com for every
// name under one that has no domain of its own.
type DomainSpec struct {
	// To: empty for a domain kept for later.
	To DomainTo `json:"to,omitempty"`
	// Redirect, in place of To, is the domain visitors are sent to for good
	// with the path they asked for: www.example.com to example.com.
	Redirect string `json:"redirect,omitempty"`
	// Allow, Deny: visitors let in and refused: addresses, ranges or names
	// of addresses lists. No allow: everyone not denied.
	Allow []string `json:"allow,omitempty"`
	Deny  []string `json:"deny,omitempty"`
	// TLS: auto (a certificate is fetched for it), manual or off.
	TLS string `json:"tls,omitempty"`
}

// DomainTo says where each path of a domain leads. The usual case is one
// thing for all of it, written as its name (site); a map has a path for
// each ({/: site, /api: api}).
type DomainTo []DomainPath

// DomainPath is one path and what it leads to: one thing, or several
// sharing the traffic by weight ({api: 90, api-next: 10}).
type DomainPath struct {
	Path    string
	Targets []Target
	// StripPath takes the path off before the request goes on.
	StripPath bool
}

// Target is what a domain leads to: "site", "container/site", "app/site",
// "service/site", with ":8080" for another port than the first; "panel" is
// capivaraflow's own pages.
type Target struct {
	Kind   string // container, service, app or panel; empty: by its name
	Name   string
	Port   int // 0: its first
	Weight int // of the traffic shared with the others
}

// TargetPanel is the target that is capivaraflow's own pages.
const TargetPanel = "panel"

// String is the target as it is written.
func (t Target) String() string {
	if t.Kind == TargetPanel {
		return TargetPanel
	}
	s := t.Name
	if t.Kind != "" {
		s = t.Kind + "/" + s
	}
	if t.Port != 0 {
		s += ":" + strconv.Itoa(t.Port)
	}
	return s
}

const targetHelp = "the name of a container or an app (site), or container/site, app/site, site:8080 for another port"

// ParseTarget reads one target.
func ParseTarget(s string) (Target, error) {
	s = strings.TrimSpace(s)
	if s == TargetPanel {
		return Target{Kind: TargetPanel}, nil
	}
	bad := fmt.Errorf("%q: write %s", s, targetHelp)
	var t Target
	if kind, rest, ok := strings.Cut(s, "/"); ok {
		switch kind {
		case "container", "service", "app":
		default:
			return t, bad
		}
		t.Kind, s = kind, rest
	}
	name, port, ok := strings.Cut(s, ":")
	if ok {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 || t.Kind == "app" {
			return t, bad
		}
		t.Port = n
	}
	if err := ValidName(name); err != nil {
		return t, bad
	}
	t.Name = name
	return t, nil
}

// MarshalJSON writes the shortest form that says the same.
func (d DomainTo) MarshalJSON() ([]byte, error) {
	if len(d) == 1 && d[0].Path == "/" {
		return json.Marshal(d[0].value())
	}
	m := map[string]any{}
	for _, p := range d {
		m[p.Path] = p.value()
	}
	return json.Marshal(m)
}

func (p DomainPath) value() any {
	var to any
	if len(p.Targets) == 1 {
		to = p.Targets[0].String()
	} else {
		split := map[string]int{}
		for _, t := range p.Targets {
			split[t.String()] = t.Weight
		}
		to = split
	}
	if p.StripPath {
		return map[string]any{"to": to, "stripPath": true}
	}
	return to
}

// UnmarshalJSON reads a target, targets sharing the traffic, or a map of
// paths.
func (d *DomainTo) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	*d = nil
	if len(b) == 0 || string(b) == "null" || string(b) == `""` {
		return nil
	}
	if b[0] == '{' {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			return err
		}
		paths := 0
		for k := range m {
			if strings.HasPrefix(k, "/") {
				paths++
			}
		}
		if paths > 0 {
			if paths != len(m) {
				return fmt.Errorf("a path for each starts with /: {/: site, /api: api}")
			}
			for k, v := range m {
				p, err := readPath(k, v)
				if err != nil {
					return fmt.Errorf("%s: %w", k, err)
				}
				*d = append(*d, p)
			}
			sort.Slice(*d, func(i, j int) bool { return (*d)[i].Path < (*d)[j].Path })
			for i := 1; i < len(*d); i++ {
				if (*d)[i].Path == (*d)[i-1].Path {
					return fmt.Errorf("the path %s is there twice", (*d)[i].Path)
				}
			}
			return nil
		}
	}
	p, err := readPath("/", b)
	if err != nil {
		return err
	}
	*d = DomainTo{p}
	return nil
}

func readPath(path string, b []byte) (DomainPath, error) {
	p := DomainPath{Path: path}
	if len(path) > 1 {
		p.Path = strings.TrimSuffix(path, "/")
	}
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '{' {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			return p, err
		}
		if to, ok := m["to"]; ok && !isNumber(to) {
			var long struct {
				To        json.RawMessage `json:"to"`
				StripPath bool            `json:"stripPath"`
			}
			dec := json.NewDecoder(bytes.NewReader(b))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&long); err != nil {
				return p, fmt.Errorf("a path leads to a name, or {to, stripPath}: %w", err)
			}
			in, err := readPath(path, long.To)
			in.StripPath = long.StripPath
			return in, err
		}
		if len(m) == 0 {
			return p, fmt.Errorf("write %s", targetHelp)
		}
		for name, w := range m {
			t, err := ParseTarget(name)
			if err != nil {
				return p, err
			}
			if err := json.Unmarshal(w, &t.Weight); err != nil {
				return p, fmt.Errorf("to share the traffic write each name and its part: {api: 90, api-next: 10}")
			}
			p.Targets = append(p.Targets, t)
		}
		sort.Slice(p.Targets, func(i, j int) bool { return p.Targets[i].String() < p.Targets[j].String() })
		return p, nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return p, fmt.Errorf("write %s", targetHelp)
	}
	t, err := ParseTarget(s)
	p.Targets = []Target{t}
	return p, err
}

func isNumber(b []byte) bool {
	var n float64
	return json.Unmarshal(b, &n) == nil
}

// Published are the ports of the server that lead to a container.
type Published []PublishedPort

// PublishedPort: Server is a port of the server, Port the container's.
type PublishedPort struct {
	Server int
	Port   int
}

func (p PublishedPort) value() any {
	if p.Server == p.Port {
		return p.Port
	}
	return fmt.Sprintf("%d:%d", p.Server, p.Port)
}

// MarshalJSON writes 30432 or "30432:5432", as a list when there are more.
func (p Published) MarshalJSON() ([]byte, error) {
	out := make([]any, len(p))
	for i, one := range p {
		out[i] = one.value()
	}
	if len(out) == 1 {
		return json.Marshal(out[0])
	}
	return json.Marshal(out)
}

// UnmarshalJSON reads one port or a list.
func (p *Published) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	list, ok := v.([]any)
	if !ok {
		list = []any{v}
	}
	*p = nil
	for _, e := range list {
		s := strings.TrimSpace(fmt.Sprint(e))
		if f, ok := e.(float64); ok {
			s = strconv.FormatFloat(f, 'f', -1, 64)
		}
		out, in, both := strings.Cut(s, ":")
		if !both {
			in = out
		}
		server, err1 := strconv.Atoi(out)
		port, err2 := strconv.Atoi(in)
		if err1 != nil || err2 != nil || server < 1 || server > 65535 || port < 1 || port > 65535 {
			return fmt.Errorf("%q: write server:container (\"30432:5432\"), or one number when both are the same", s)
		}
		*p = append(*p, PublishedPort{Server: server, Port: port})
	}
	return nil
}
