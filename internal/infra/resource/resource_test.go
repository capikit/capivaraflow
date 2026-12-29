package resource

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// Every kind lists exactly the fields its spec has, so the CLI flags, forms
// and the files never offer one that does not exist or miss one.
func TestKindFieldsMatchSpecs(t *testing.T) {
	for _, k := range Kinds() {
		got := k.FieldNames()
		sort.Strings(got)
		want := jsonFields(k.spec)
		if want == nil {
			want = []string{}
		}
		if len(got) == 0 {
			got = []string{}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: fields %v, spec has %v", k.Name, got, want)
		}
		if k.NewSpec() == nil {
			t.Errorf("%s: no spec", k.Name)
		}
		seen := map[string]bool{}
		for _, a := range k.Actions {
			if seen[a.Name] {
				t.Errorf("%s: action %s twice", k.Name, a.Name)
			}
			seen[a.Name] = true
			if a.Mode == "" || a.Help == "" {
				t.Errorf("%s: action %s needs a mode and help", k.Name, a.Name)
			}
		}
	}
}

func TestKindOf(t *testing.T) {
	if k := KindOf("Containers"); k == nil || k.Name != "container" {
		t.Fatalf("KindOf plural: %+v", k)
	}
	if KindOf("ingress") != nil {
		t.Fatal("unknown kind found")
	}
	k := KindOf("job")
	if _, ok := k.Field("schedule"); !ok {
		t.Fatal("job has schedule")
	}
	if _, ok := k.Field("nope"); ok {
		t.Fatal("job has no nope")
	}
	if _, ok := k.Action("run"); !ok {
		t.Fatal("job runs")
	}
	if _, ok := k.Action("nope"); ok {
		t.Fatal("no nope action")
	}
	if len(KindNames()) != len(Kinds()) {
		t.Fatal("names")
	}
}

func TestDecodeFlatAndNested(t *testing.T) {
	objs, err := Decode([]byte(`
kind: Container
name: api
project: Shop
labels: {tier: back, n: 1}
image: api:1.2
copies: 3
port: [8080, {port: 9090, name: metrics}]
env:
  LOG: info
  N: 2
  DB: {secret: db, key: password}
volumes: ["data:/var/lib/data:ro"]
---
kind: domain
metadata: {name: api.localhost}
spec:
  to: api:8080
---
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(objs) != 2 {
		t.Fatalf("got %d objects", len(objs))
	}
	d := objs[0]
	if d.Kind != "container" || d.Name != "api" || d.Project != "Shop" || d.Labels["n"] != "1" {
		t.Fatalf("meta: %+v", d)
	}
	var spec ContainerSpec
	if err := DecodeSpec(d, &spec); err != nil {
		t.Fatal(err)
	}
	if *spec.Copies != 3 || spec.Port[1].Name != "metrics" || spec.Env["N"].Value != "2" || spec.Env["DB"].Secret != "db" {
		t.Fatalf("spec: %+v", spec)
	}
	if m := spec.Volumes[0]; m.Volume != "data" || m.Path != "/var/lib/data" || !m.ReadOnly {
		t.Fatalf("mount: %+v", m)
	}
	r := objs[1]
	if r.Name != "api.localhost" || r.Kind != "domain" {
		t.Fatalf("domain: %+v", r)
	}
	var ds DomainSpec
	if err := DecodeSpec(r, &ds); err != nil || ds.To[0].Targets[0].Port != 8080 {
		t.Fatalf("domain spec: %+v %v", ds, err)
	}

	// Back out: ports without names are numbers, env values strings.
	out := EncodeSpec(spec)
	b, _ := json.Marshal(Object{Kind: "container", Name: "api", Spec: out})
	s := string(b)
	for _, want := range []string{`"port":[8080,{"name":"metrics","port":9090}]`, `"LOG":"info"`, `"DB":{"key":"password","secret":"db"}`, `"kind":"container"`} {
		if !strings.Contains(s, want) {
			t.Errorf("%s missing in %s", want, s)
		}
	}
	y, err := EncodeYAML(d.Clean())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(y), "kind: container\nname: api\nproject: Shop\nlabels:") || !strings.Contains(string(y), "image: api:1.2") {
		t.Fatalf("yaml:\n%s", y)
	}
	// image comes before copies (catalog order).
	if strings.Index(string(y), "image:") > strings.Index(string(y), "copies:") {
		t.Fatalf("order:\n%s", y)
	}
	again, err := Decode(y)
	if err != nil || len(again) != 1 {
		t.Fatal(err)
	}
}

func TestDecodeErrors(t *testing.T) {
	for in, want := range map[string]string{
		"":                             "empty",
		"name: x":                      "kind:",
		"- a":                          "key: value",
		"kind: 3\nname: x":             "text",
		"kind: container\nlabels: [a]": "labels",
		"kind: container\nname: [":     "document 1",
	} {
		_, err := Decode([]byte(in))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
	list, err := Decode([]byte(`[{"kind":"volume","name":"data","sizeMb":5}]`))
	if err != nil || len(list) != 1 || list[0].Spec["sizeMb"] == nil {
		t.Fatalf("json list: %+v %v", list, err)
	}
}

func TestDecodeSpecErrors(t *testing.T) {
	var spec ContainerSpec
	err := DecodeSpec(Object{Kind: "container", Spec: map[string]any{"copie": 3}}, &spec)
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || ve.Field != "copie" || !strings.Contains(ve.Message, "copies") {
		t.Fatalf("unknown field: %v", err)
	}
	err = DecodeSpec(Object{Kind: "container", Spec: map[string]any{"copies": "x"}}, &spec)
	if !errors.As(err, &ve) || !strings.Contains(ve.Message, "whole number") {
		t.Fatalf("type: %v", err)
	}
	for _, bad := range []map[string]any{
		{"port": []any{true}}, {"port": []any{"x"}}, {"port": []any{map[string]any{"nope": 1}}},
		{"env": map[string]any{"A": []any{1}}}, {"env": map[string]any{"A": map[string]any{"x": 1}}},
		{"volumes": []any{"nocolon"}}, {"volumes": []any{"a:/b:zz"}}, {"volumes": []any{map[string]any{"x": 1}}},
	} {
		if err := DecodeSpec(Object{Kind: "container", Spec: bad}, &spec); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
	// A line that reads itself names its field, which is said once.
	err = DecodeSpec(Object{Kind: "container", Spec: map[string]any{"image": "a:1", "volumes": []any{"data"}}}, &spec)
	if !errors.As(err, &ve) || ve.Field != "volumes" || strings.Count(err.Error(), "volumes:") != 1 {
		t.Fatalf("a badly written volume: %v", err)
	}
	var p ContainerSpec
	if err := DecodeSpec(Object{Kind: "container", Spec: map[string]any{"port": []any{"80"}, "env": map[string]any{"B": true, "F": 1.5, "N": nil},
		"volumes": []any{"/srv:/srv:rw", map[string]any{"volume": "v", "path": "/v"}}}}, &p); err != nil {
		t.Fatal(err)
	}
	if p.Port[0].Port != 80 || p.Env["B"].Value != "true" || p.Env["F"].Value != "1.5" || p.Volumes[0].HostPath != "/srv" || p.Volumes[1].String() != "v:/v" {
		t.Fatalf("copy: %+v", p)
	}
	if (Mount{HostPath: "/a", Path: "/b", ReadOnly: true}).String() != "/a:/b:ro" {
		t.Fatal("mount string")
	}
}

func TestMergeAndDiff(t *testing.T) {
	base := map[string]any{"image": "a:1", "copies": 3, "env": map[string]any{"A": "1", "B": "2"}, "port": []any{80}}
	got := Merge(base, map[string]any{"copies": 5, "env": map[string]any{"B": nil, "C": "3"}, "port": nil, "health": map[string]any{"liveness": map[string]any{"path": "/"}}})
	want := map[string]any{"image": "a:1", "copies": 5, "env": map[string]any{"A": "1", "C": "3"}, "health": map[string]any{"liveness": map[string]any{"path": "/"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("merge: %v", got)
	}
	ch := Diff(base, got)
	var fields []string
	for _, c := range ch {
		fields = append(fields, c.Field)
	}
	if strings.Join(fields, ",") != "copies,env.B,env.C,health,port" {
		t.Fatalf("diff fields: %v", fields)
	}
	txt := FormatChanges(ch)
	for _, want := range []string{"- env.B: \"2\"", "+ env.C: \"3\"", "~ copies: 3 -> 5"} {
		if !strings.Contains(txt, want) {
			t.Errorf("%q missing in\n%s", want, txt)
		}
	}
	// Numbers of either kind are the same; empty values are no change.
	if d := Diff(map[string]any{"n": json.Number("3"), "s": ""}, map[string]any{"n": 3, "b": false}); len(d) != 0 {
		t.Fatalf("same: %v", d)
	}
	if s := short(strings.Repeat("x", 100)); len(s) != 80 {
		t.Fatal("short")
	}
}

func TestFlags(t *testing.T) {
	if FlagName("memoryMb") != "memory-mb" || FlagName("image") != "image" {
		t.Fatal("flag names")
	}
	k := KindOf("container")
	f := func(name string) Field { x, _ := k.Field(name); return x }
	cases := []struct {
		field string
		in    []string
		want  any
	}{
		{"image", []string{"a", "b"}, "b"},
		{"copies", []string{"4"}, int64(4)},
		{"cpus", []string{"0.5"}, 0.5},
		{"stopped", []string{""}, true},
		{"stopped", []string{"false"}, false},
		{"port", []string{"80,443", "9090"}, []any{"80", "443", "9090"}},
		{"port", []string{""}, []any{}},
		{"env", []string{"A=1", "DB=secret:db/password", "C=config:web/mode", "X=secret:bad"}, map[string]any{"A": "1", "DB": map[string]any{"secret": "db", "key": "password"}, "C": map[string]any{"config": "web", "key": "mode"}, "X": "secret:bad"}},
		{"health", []string{`{"readiness":{"path":"/"}}`}, map[string]any{"readiness": map[string]any{"path": "/"}}},
		{"health", []string{"/health"}, "/health"},
		{"strategy", []string{"recreate"}, "recreate"},
	}
	for _, c := range cases {
		got, err := FieldValue(f(c.field), c.in)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %v: %#v %v", c.field, c.in, got, err)
		}
	}
	if v, err := FieldValue(f("image"), nil); v != nil || err != nil {
		t.Fatal("nothing typed")
	}
	for name, in := range map[string]string{"copies": "x", "cpus": "x", "stopped": "maybe", "env": "nokey", "health": "{", "strategy": "blue"} {
		if _, err := FieldValue(f(name), []string{in}); err == nil {
			t.Errorf("%s %q: no error", name, in)
		}
	}
	spec := map[string]any{"health": "x"}
	if err := SetPath(spec, "health.readiness.port=8080"); err != nil {
		t.Fatal(err)
	}
	if err := SetPath(spec, "command=[\"a\",\"b\"]"); err != nil {
		t.Fatal(err)
	}
	if err := SetPath(spec, "path=/up"); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"health": map[string]any{"readiness": map[string]any{"port": float64(8080)}}, "command": []any{"a", "b"}, "path": "/up"}
	if !reflect.DeepEqual(spec, want) {
		t.Fatalf("set: %v", spec)
	}
	if SetPath(spec, "novalue") == nil || SetPath(spec, "=1") == nil {
		t.Fatal("bad set")
	}
}

func TestNamesAndLabels(t *testing.T) {
	if ValidName("api-v2") != nil || ValidName("Api") == nil || ValidName("-a") == nil {
		t.Fatal("names")
	}
	if ValidLabels(map[string]string{"app": "api", "a.b/c": ""}) != nil {
		t.Fatal("good labels")
	}
	if ValidLabels(map[string]string{"bad key": "x"}) == nil || ValidLabels(map[string]string{"k": "bad value"}) == nil {
		t.Fatal("bad labels")
	}
	many := map[string]string{}
	for i := range 33 {
		many[string(rune('a'+i%26))+strings.Repeat("x", i)] = "v"
	}
	if ValidLabels(many) == nil {
		t.Fatal("too many")
	}
	o := Object{Kind: "container", Name: "x", Status: &Status{State: StateReady}, Meta: &Meta{}}
	if c := o.Clean(); c.Status != nil || c.Meta != nil || o.Ref() != "container/x" {
		t.Fatal("clean/ref")
	}
	b, _ := json.Marshal(o)
	var back Object
	if err := json.Unmarshal(b, &back); err != nil || back.Name != "x" || back.Spec == nil {
		t.Fatalf("round trip: %v", err)
	}
	if typeWord("map") != "key: value pairs" || typeWord("float64") != "a number" || typeWord("bool") != "true or false" || typeWord("string") != "text" || typeWord("slice") != "a list" || typeWord("chan") != "chan" {
		t.Fatal("type words")
	}
}
