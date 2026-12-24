package modules

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// located walks a module.yaml along the types it is read into and says, with
// the line and the step, the first key that does not exist or value of the
// wrong kind. It returns nil when it has nothing better to say than the
// decoder.
func located(doc *yaml.Node, into reflect.Type) error {
	if doc.Kind == yaml.DocumentNode && len(doc.Content) == 1 {
		doc = doc.Content[0]
	}
	return walk(doc, into, "")
}

func walk(n *yaml.Node, t reflect.Type, where string) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if n.Tag == "!!null" || t.Kind() == reflect.Interface {
		return nil
	}
	wrong := func(want string) error {
		return fmt.Errorf("line %d%s: this must be %s", n.Line, where, want)
	}
	switch t.Kind() {
	case reflect.Struct:
		if n.Kind != yaml.MappingNode {
			return wrong("a group of KEY: value lines")
		}
		fields := map[string]reflect.Type{}
		var names []string
		for i := range t.NumField() {
			f := t.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if f.IsExported() && name != "" && name != "-" {
				fields[name] = f.Type
				names = append(names, name)
			}
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Tag == "!!merge" {
				continue
			}
			ft, ok := fields[k.Value]
			if !ok {
				return fmt.Errorf("line %d%s: unknown field %q%s", k.Line, where, k.Value, meant(k.Value, names))
			}
			if err := walk(v, ft, where+inside(k.Value, v)); err != nil {
				return err
			}
		}
	case reflect.Map:
		if n.Kind != yaml.MappingNode {
			return wrong("a group of KEY: value lines")
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if err := walk(n.Content[i+1], t.Elem(), where); err != nil {
				return err
			}
		}
	case reflect.Slice:
		if n.Kind != yaml.SequenceNode {
			return wrong("a list")
		}
		for _, v := range n.Content {
			at := where
			if id := named(v); id != "" && (strings.HasSuffix(where, ", step") || strings.HasSuffix(where, ", trigger")) {
				at += fmt.Sprintf(" %q", id)
			}
			if err := walk(v, t.Elem(), at); err != nil {
				return err
			}
		}
	case reflect.String:
		if n.Kind != yaml.ScalarNode {
			return wrong("text")
		}
		if n.Tag != "!!str" && n.Tag != "!!timestamp" {
			return fmt.Errorf("line %d%s: %s must be text: write it in quotes, %q", n.Line, where, n.Value, n.Value)
		}
	case reflect.Bool:
		if n.Tag != "!!bool" {
			return wrong("true or false")
		}
	case reflect.Int:
		if n.Tag != "!!int" {
			return wrong("a whole number")
		}
	}
	return nil
}

// inside names what a list holds, for the errors inside it.
func inside(key string, v *yaml.Node) string {
	if v.Kind == yaml.SequenceNode {
		switch key {
		case "nodes":
			return ", step"
		case "triggers":
			return ", trigger"
		}
	}
	return ""
}

// named is the "type" of a step or trigger.
func named(n *yaml.Node) string {
	for i := 0; n.Kind == yaml.MappingNode && i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == "type" {
			return n.Content[i+1].Value
		}
	}
	return ""
}

// lineOf is the line where a step or trigger starts (0 when unknown).
func lineOf(doc *yaml.Node, list, typ string) int {
	if doc.Kind == yaml.DocumentNode && len(doc.Content) == 1 {
		doc = doc.Content[0]
	}
	for i := 0; doc.Kind == yaml.MappingNode && i+1 < len(doc.Content); i += 2 {
		if doc.Content[i].Value != list {
			continue
		}
		for _, v := range doc.Content[i+1].Content {
			if named(v) == typ {
				return v.Line
			}
		}
	}
	return 0
}

// meant suggests the field a mistyped name is closest to.
func meant(got string, names []string) string {
	best, far := "", 3
	for _, n := range names {
		if d := distance(strings.ToLower(got), strings.ToLower(n)); d < far {
			best, far = n, d
		}
	}
	if best == "" {
		slices.Sort(names)
		return "; it takes " + strings.Join(names, ", ")
	}
	return fmt.Sprintf("; did you mean %q?", best)
}

// distance counts the letters to add, drop, change or swap with the next.
func distance(a, b string) int {
	x, y := []rune(a), []rune(b)
	d := make([][]int, len(x)+1)
	for i := range d {
		d[i] = make([]int, len(y)+1)
		d[i][0] = i
	}
	for j := range y {
		d[0][j+1] = j + 1
	}
	for i := 1; i <= len(x); i++ {
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(x)][len(y)]
}

// at is where a step or trigger is written, for the errors about it.
func (m *Manifest) at(list, typ string) string {
	if m.doc != nil {
		if n := lineOf(m.doc, list, typ); n > 0 {
			return fmt.Sprintf(" (line %d)", n)
		}
	}
	return ""
}
