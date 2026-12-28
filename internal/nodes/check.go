package nodes

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/dop251/goja"
)

// CheckParams finds settings of a step that cannot work, before it is saved
// from a file or published: key/value settings in a shape the step cannot
// read, and JavaScript code that does not parse. A step that runs while
// ignoring them would report success without doing what was asked, so these
// are errors, not warnings. params are the step's settings as stored
// (key/value settings already turned into lists by KeyValueList).
func CheckParams(d Descriptor, params map[string]any) []string {
	var probs []string
	for _, ps := range d.Params {
		v, set := params[ps.Name]
		if !set || v == nil {
			continue
		}
		switch ps.Type {
		case TKeyValue:
			if msg := checkKeyValue(KeyValueList(v)); msg != "" {
				probs = append(probs, fmt.Sprintf("%s: %s", ps.Name, msg))
			}
		case TCode:
			code, ok := v.(string)
			if !ok || strings.TrimSpace(code) == "" || codeLanguage(ps, params) != "javascript" {
				continue
			}
			if msg := CheckJavaScript(code); msg != "" {
				probs = append(probs, fmt.Sprintf("%s: %s", ps.Name, msg))
			}
		}
	}
	return probs
}

// keyValueShape is how a key/value setting is written, for error messages.
const keyValueShape = `write the pairs as a map ({amount: 21}) or a list of {name, value}`

// checkKeyValue says what is wrong with a key/value setting, or "".
func checkKeyValue(v any) string {
	if s, ok := v.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "{{") {
		return "" // an expression that yields the pairs when the step runs
	}
	list, ok := v.([]any)
	if !ok {
		return fmt.Sprintf("expected pairs, got %s; %s", kindOf(v), keyValueShape)
	}
	for i, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			return fmt.Sprintf("item %d is %s, not a pair; %s", i+1, kindOf(it), keyValueShape)
		}
		name, _ := m["name"].(string)
		if strings.TrimSpace(name) != "" {
			continue
		}
		// The editor adds a blank row when someone clicks "add"; an empty
		// row is skipped when the step runs. A value without a name is not.
		if v, has := m["value"]; has && v != nil && v != "" {
			return fmt.Sprintf("item %d has a value but no name; %s", i+1, keyValueShape)
		}
		if len(m) > 0 && m["name"] == nil && m["value"] == nil {
			return fmt.Sprintf("item %d has neither name nor value; %s", i+1, keyValueShape)
		}
	}
	return ""
}

// codeLanguage is the language a code setting is written in.
func codeLanguage(ps ParamSpec, params map[string]any) string {
	if ps.LanguageFrom != "" {
		if l, ok := params[ps.LanguageFrom].(string); ok && l != "" {
			return l
		}
		return "javascript" // the Code step's default
	}
	if ps.Language != "" {
		return ps.Language
	}
	return "javascript"
}

// codePos is where goja places a syntax error: "at code:LINE:COL".
var codePos = regexp.MustCompile(`at code:(\d+):\d+`)

// CheckJavaScript parses code the way the Code step runs it (the body of a
// function) and returns the syntax error, or "".
func CheckJavaScript(code string) string {
	if _, err := goja.Compile("code", "(function(){\n"+code+"\n})()", false); err != nil {
		msg := err.Error()
		if i := strings.Index(msg, "\n"); i > 0 {
			msg = msg[:i]
		}
		msg = strings.TrimPrefix(msg, "SyntaxError: ")
		// The code is wrapped in a function, one line down: count the lines
		// the way the person wrote them (an error past the end is on the last).
		if m := codePos.FindStringSubmatch(msg); m != nil {
			line, _ := strconv.Atoi(m[1])
			last := strings.Count(code, "\n") + 1
			line = min(max(line-1, 1), last)
			msg = strings.Replace(msg, m[0], fmt.Sprintf("on line %d", line), 1)
		}
		return "JavaScript syntax error: " + msg
	}
	return ""
}

func kindOf(v any) string {
	switch v.(type) {
	case string:
		return "text"
	case float64, int, int64, float32:
		return "a number"
	case bool:
		return "true/false"
	case []any:
		return "a list"
	case map[string]any:
		return "an object"
	}
	return fmt.Sprintf("%T", v)
}

// Missing lists the settings a step cannot do without and that nobody filled
// in: required ones that count with the other values and have no default.
func Missing(d Descriptor, params map[string]any) []ParamSpec {
	var out []ParamSpec
	for _, p := range d.Params {
		if !p.Required || !Counts(p, d.Params, params) {
			continue
		}
		v, set := params[p.Name]
		if !set || v == nil {
			v = p.Default
		}
		empty := v == nil
		switch x := v.(type) {
		case string:
			empty = strings.TrimSpace(x) == ""
		case []any:
			empty = len(x) == 0
		case map[string]any:
			empty = len(x) == 0
		}
		if empty {
			out = append(out, p)
		}
	}
	return out
}
