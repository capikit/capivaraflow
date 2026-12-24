package resource

import (
	"encoding/json"
	"strings"
	"testing"
)

// Where a domain leads is written the short way it is thought of, and read
// back the same.
func TestDomainTo(t *testing.T) {
	for in, want := range map[string]string{
		`""`:                                   `{}`,
		`null`:                                 `{}`,
		`"site"`:                               `"site"`,
		`"container/api"`:                      `"container/api"`,
		`"app/shop"`:                           `"app/shop"`,
		`"service/web:80"`:                     `"service/web:80"`,
		`"panel"`:                              `"panel"`,
		`{"api":90,"api-next":10}`:             `{"api":90,"api-next":10}`,
		`{"/":"site"}`:                         `"site"`,
		`{"/api/":"api:8080","/":"site"}`:      `{"/":"site","/api":"api:8080"}`,
		`{"/a":{"to":"api","stripPath":true}}`: `{"/a":{"stripPath":true,"to":"api"}}`,
		`{"/a":{"to":{"x":1,"y":2},"stripPath":true}}`: `{"/a":{"stripPath":true,"to":{"x":1,"y":2}}}`,
		`{"/a":{"to":"api"}}`:                          `{"/a":"api"}`,
		`{"/":{"api":1,"next":0},"/v2":"next"}`:        `{"/":{"api":1,"next":0},"/v2":"next"}`,
		`{"to":3,"other":1}`:                           `{"other":1,"to":3}`,
	} {
		var d DomainTo
		if err := json.Unmarshal([]byte(in), &d); err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		out, err := json.Marshal(d)
		if err != nil || string(out) != want {
			t.Errorf("%s: written %s, want %s (%v)", in, out, want, err)
		}
	}
	for in, want := range map[string]string{
		`7`:                              "the name of a container or an app",
		`["site"]`:                       "the name of a container or an app",
		`"Site!"`:                        "the name of a container or an app",
		`"pod/site"`:                     "the name of a container or an app",
		`"site:0"`:                       "the name of a container or an app",
		`"site:http"`:                    "the name of a container or an app",
		`"app/site:80"`:                  "the name of a container or an app",
		`{}`:                             "the name of a container or an app",
		`{"/":"site","api":1}`:           "a path for each starts with /",
		`{"api":"x"}`:                    "each name and its part",
		`{"/a":"x","/a/":"y"}`:           "twice",
		`{"/a":{"to":"x","strip":true}}`: "stripPath",
		`{"bad name":1}`:                 "the name of a container or an app",
	} {
		var d DomainTo
		if err := json.Unmarshal([]byte(in), &d); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", in, err, want)
		}
	}
}

func TestPublished(t *testing.T) {
	for in, want := range map[string]string{
		`5432`:                  `5432`,
		`"5432"`:                `5432`,
		`"15432:5432"`:          `"15432:5432"`,
		`["15432:5432", 30000]`: `["15432:5432",30000]`,
	} {
		var p Published
		if err := json.Unmarshal([]byte(in), &p); err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if out, _ := json.Marshal(p); string(out) != want {
			t.Errorf("%s: written %s, want %s", in, out, want)
		}
	}
	for _, in := range []string{`"http"`, `0`, `70000`, `1.5`, `"1:2:3"`, `{"port":1}`, `"127.0.0.1:80:80"`} {
		var p Published
		if err := json.Unmarshal([]byte(in), &p); err == nil {
			t.Errorf("%s accepted: %+v", in, p)
		}
	}
}

// The command's --to takes a name, a path for each, or JSON.
func TestTargetFlag(t *testing.T) {
	f, _ := KindOf("domain").Field("to")
	for want, typed := range map[string][]string{
		`"site"`:                    {"site"},
		`{"/":"site","/api":"api"}`: {"/=site", "/api=api"},
		`{"api":90,"next":10}`:      {`{"api":90,"next":10}`},
	} {
		v, err := FieldValue(f, typed)
		b, _ := json.Marshal(v)
		if err != nil || string(b) != want {
			t.Errorf("%v: %s %v, want %s", typed, b, err, want)
		}
	}
	for _, typed := range [][]string{{"/api"}, {"api", "/x=y"}, {"/x="}} {
		if v, err := FieldValue(f, typed); err == nil {
			t.Errorf("%v accepted: %v", typed, v)
		}
	}
}
