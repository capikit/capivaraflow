package nodes_test

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"

	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
)

// nodesI18nFile holds the pt-BR and es translations of the node catalog texts,
// keyed by the English source string. The interface reads it to translate the
// palette, the step settings and their help texts.
const nodesI18nFile = "../ui/web/src/lib/i18n/nodes.json"

// untranslatable lists node texts that read the same in every language (product
// and technical names, commands), so they need no entry in nodes.json.
var untranslatable = map[string]bool{}

func init() {
	for _, s := range []string{
		"Base64", "Content-Type", "CSV", "DELETE", "GET", "HEAD", "PATCH", "POST", "PUT",
		"HS256", "HS384", "HS512", "Hex", "HTML", "JavaScript", "JSON", "Markdown", "MarkdownV2",
		"Node.js", "Go", "PHP", "Python", "Ruby", "SHA-256", "SHA-384", "SHA-512", "Shell", "SQL",
		"TCP", "UDP", "URL", "UUID", "XML", "npm start",
		"MongoDB", "Redis", "SMTP", "SSH", "STARTTLS", "TLS",
	} {
		untranslatable[s] = true
	}
}

// nodeTexts returns the user-facing texts of the built-in node catalog that need a
// translation. Rules:
//   - every node's DisplayName and Description;
//   - for every param, recursively through the Fields of collection params: Label,
//     Description and each option Label;
//   - a Placeholder only when it is plain prose: it contains a space and none of
//     the characters { } / < * [ , (those mark expressions, paths, URLs, code,
//     cron lines and lists of field names);
//   - empty strings and the names in untranslatable are skipped.
func nodeTexts(ds []nodes.Descriptor) map[string]string {
	out := map[string]string{}
	add := func(s, where string) {
		if strings.TrimSpace(s) == "" || untranslatable[s] {
			return
		}
		if _, ok := out[s]; !ok {
			out[s] = where
		}
	}
	var params func(ps []nodes.ParamSpec, where string)
	params = func(ps []nodes.ParamSpec, where string) {
		for _, p := range ps {
			w := where + "." + p.Name
			add(p.Label, w+" label")
			add(p.Description, w+" description")
			for _, o := range p.Options {
				add(o.Label, w+" option "+o.Value)
			}
			if isProse(p.Placeholder) {
				add(p.Placeholder, w+" placeholder")
			}
			params(p.Fields, w)
		}
	}
	for _, d := range ds {
		add(d.DisplayName, d.Type+" displayName")
		add(d.Description, d.Type+" description")
		params(d.Params, d.Type)
	}
	return out
}

// isProse reports whether a placeholder is a sentence to translate rather than
// code, an expression, a path or sample data.
func isProse(s string) bool {
	return strings.Contains(s, " ") && !strings.ContainsAny(s, "{}/<*[,")
}

// builtinDescriptors builds the registry the way internal/app does.
func builtinDescriptors() []nodes.Descriptor {
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	reg.Register(native.All()...)
	return reg.List()
}

// TestNodeTextsTranslated fails when a text of a built-in node or connection type
// has no pt-BR and es entry in nodes.json, so a new or reworded one must bring its
// translations.
func TestNodeTextsTranslated(t *testing.T) {
	raw, err := os.ReadFile(nodesI18nFile)
	if err != nil {
		t.Fatal(err)
	}
	var tr map[string][]string
	if err := json.Unmarshal(raw, &tr); err != nil {
		t.Fatalf("%s: %v", nodesI18nFile, err)
	}
	// A connection type is read like a step: its name, its fields. The modules
	// that sign in to an account add two more (package modules).
	texts := nodeTexts(builtinDescriptors())
	types := []nodes.Descriptor{{Type: "sign-in", Params: []nodes.ParamSpec{{Label: "Client ID"}, {Label: "Client secret"}}}}
	for _, c := range native.Credentials() {
		types = append(types, nodes.Descriptor{Type: c.Name, DisplayName: c.DisplayName, Params: c.Fields})
	}
	for s, where := range nodeTexts(types) {
		texts[s] = where
	}
	var missing []string
	for s, where := range texts {
		v, ok := tr[s]
		if !ok || len(v) != 2 || v[0] == "" || v[1] == "" {
			missing = append(missing, where+": "+s)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("%d node texts lack [pt-BR, es] translations in %s:\n%s", len(missing), nodesI18nFile, strings.Join(missing, "\n"))
	}
}
