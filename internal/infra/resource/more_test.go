package resource

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/domain"
)

// fieldOf fails the test when the error is not a ValidationError naming
// the field.
func fieldOf(t *testing.T, err error, field string) *domain.ValidationError {
	t.Helper()
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want a validation error on %q, got %v", field, err)
	}
	if ve.Field != field {
		t.Fatalf("error names %q, want %q (%v)", ve.Field, field, err)
	}
	return ve
}

func TestYAMLRoundTripKeepsEverything(t *testing.T) {
	in := `kind: container
name: api
project: Shop
labels:
  app: api
  tier: back
image: api:1.2
command:
  - serve
  - --port=8080
env:
  DB:
    key: password
    secret: db
  LOG: info
copies: 3
cpus: 0.5
strategy: recreate
`
	objs, err := Decode([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	out, err := EncodeYAML(objs...)
	if err != nil {
		t.Fatal(err)
	}
	// Catalog order: image, command, env (container fields), then
	// replicas, strategy... cpus comes before replicas too.
	want := `kind: container
name: api
project: Shop
labels:
  app: api
  tier: back
image: api:1.2
command:
  - serve
  - --port=8080
env:
  DB:
    key: password
    secret: db
  LOG: info
cpus: 0.5
copies: 3
strategy: recreate
`
	if string(out) != want {
		t.Fatalf("yaml:\n%s\nwant:\n%s", out, want)
	}
	again, err := Decode(out)
	if err != nil || len(again) != 1 {
		t.Fatalf("decode again: %v", err)
	}
	if !reflect.DeepEqual(again[0], objs[0]) {
		t.Fatalf("round trip differs:\n%#v\n%#v", again[0], objs[0])
	}
}

func TestEncodeYAMLSeveralWithStatusAndUnknownFields(t *testing.T) {
	ts := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	a := Object{
		Kind: "volume", Name: "data",
		Spec:   map[string]any{"zeta": "z", "alpha": "a", "sizeMb": json.Number("5"), "ratio": json.Number("1.5")},
		Status: &Status{State: StateIdle, Summary: "5 MB"},
		Meta:   &Meta{CreatedAt: ts, UpdatedAt: ts, Owner: "container/api", Version: 2},
	}
	b := Object{Kind: "nothing", Name: "x", Spec: map[string]any{"b": 1, "a": 2}}
	out, err := EncodeYAML(a, b)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	docs := strings.Split(s, "---\n")
	if len(docs) != 2 {
		t.Fatalf("want 2 documents:\n%s", s)
	}
	// Fields not in the catalog fall back to their names; numbers are
	// plain, not quoted; status and meta come last. (Where unknown fields
	// fall relative to the catalog's first field is not asserted: see the
	// fieldOrder rank-0 tie reported with these tests.)
	first := docs[0]
	if !strings.Contains(first, "\nsizeMb: 5\n") {
		t.Fatalf("sizeMb:\n%s", first)
	}
	order := []string{"kind: volume", "name: data", "alpha: a", "ratio: 1.5", "zeta: z", "status:", "state: idle", "summary: 5 MB", "meta:", "owner: container/api", "version: 2"}
	last := -1
	for _, w := range order {
		i := strings.Index(first, w)
		if i < 0 || i < last {
			t.Fatalf("%q missing or out of order in:\n%s", w, first)
		}
		last = i
	}
	// An unknown kind: every field ranks the same, so names decide.
	if docs[1] != "kind: nothing\nname: x\na: 2\nb: 1\n" {
		t.Fatalf("second:\n%s", docs[1])
	}
	if out, err := EncodeYAML(); err != nil || len(out) != 0 {
		t.Fatalf("nothing: %q %v", out, err)
	}
}

type badYAML struct{}

func (badYAML) MarshalYAML() (any, error) { return nil, errors.New("cannot write this") }

// aliasYAML produces a node that only the encoder itself refuses.
type aliasYAML struct{}

func (aliasYAML) MarshalYAML() (any, error) { return &yaml.Node{Kind: yaml.AliasNode}, nil }

func TestEncodeYAMLSpecError(t *testing.T) {
	_, err := EncodeYAML(Object{Kind: "container", Name: "x"}, Object{Kind: "container", Name: "y", Spec: map[string]any{"image": aliasYAML{}}})
	if err == nil || !strings.Contains(err.Error(), "alias") {
		t.Fatalf("want the encoder's error, got %v", err)
	}
	_, err = EncodeYAML(Object{Kind: "container", Name: "x", Spec: map[string]any{"image": badYAML{}}})
	if err == nil || !strings.Contains(err.Error(), "cannot write this") {
		t.Fatalf("want the value's error, got %v", err)
	}
}

func TestPlain(t *testing.T) {
	got := plain(map[string]any{
		"i": json.Number("42"),
		"f": json.Number("2.5"),
		"l": []any{json.Number("1"), "x", map[string]any{"n": json.Number("-7")}},
		"s": "text",
	})
	want := map[string]any{"i": int64(42), "f": 2.5, "l": []any{int64(1), "x", map[string]any{"n": int64(-7)}}, "s": "text"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("plain: %#v", got)
	}
}

func TestNormalizeYAMLNonStringKeys(t *testing.T) {
	objs, err := Decode([]byte("kind: config\nname: c\ndata:\n  1: one\n  true: yes\nlist:\n  - {2: two}\n"))
	if err != nil {
		t.Fatal(err)
	}
	data, ok := objs[0].Spec["data"].(map[string]any)
	if !ok || data["1"] != "one" || data["true"] != "yes" {
		t.Fatalf("data: %#v", objs[0].Spec["data"])
	}
	l, ok := objs[0].Spec["list"].([]any)
	if !ok || !reflect.DeepEqual(l[0], map[string]any{"2": "two"}) {
		t.Fatalf("list: %#v", objs[0].Spec["list"])
	}
	// Direct: a map[any]any inside a list inside a map[string]any.
	got := normalizeYAML(map[string]any{"a": []any{map[any]any{3: map[any]any{"x": 1}}}})
	want := map[string]any{"a": []any{map[string]any{"3": map[string]any{"x": 1}}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("normalize: %#v", got)
	}
	if normalizeYAML(5) != 5 {
		t.Fatal("scalar")
	}
}

func TestDecodeMoreErrors(t *testing.T) {
	cases := map[string]string{
		"kind: container\nname: 3":               "name",
		"kind: container\nname: x\nproject: [a]": "project",
		"---\n---\n":                             "holds no resource",
		"kind: container\n---\nkind: [x]":        "document 2",
		`[{"kind": 3}]`:                          "kind",
		`[1, 2`:                                  "",
		"kind: container\nname: x\n---\nname: y": "document 2: say what it is",
	}
	for in, want := range cases {
		_, err := Decode([]byte(in))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
	// The field is named, as text is expected.
	_, err := Decode([]byte("kind: container\nname: 3"))
	if ve := fieldOf(t, errors.Unwrap(err), "name"); !strings.Contains(ve.Message, "text") {
		t.Fatalf("message: %v", ve)
	}
	// Blank values are no values; spaces are trimmed; the kind is lowercased.
	objs, err := Decode([]byte("kind: ' Container '\nname: ' web '\nproject: ~\nlabels: ~\n"))
	if err != nil || objs[0].Kind != "container" || objs[0].Name != "web" || objs[0].Project != "" || objs[0].Labels != nil {
		t.Fatalf("blank: %+v %v", objs, err)
	}
}

func TestObjectJSONRoundTripWithStatusAndMeta(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	o := Object{
		Kind: "container", Name: "api", Project: "Shop", Labels: map[string]string{"app": "api"},
		Spec: map[string]any{"image": "api:1", "copies": 2, "kind": "ignored", "status": "ignored"},
		Status: &Status{State: StateProgressing, Reason: "Rolling", Message: "1 of 2", Summary: "1/2 ready",
			Details: map[string]any{"ready": 1}},
		Meta: &Meta{CreatedAt: ts, UpdatedAt: ts, CreatedBy: "ana", Owner: "x/y",
			ManagedBy: &Managed{Workflow: "wf1", WorkflowName: "Deploy", Node: "n1"}, Version: 3},
	}
	b, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m["kind"] != "container" || m["image"] != "api:1" || m["project"] != "Shop" {
		t.Fatalf("flat json: %s", b)
	}
	var back Object
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Kind != "container" || back.Name != "api" || back.Project != "Shop" || back.Labels["app"] != "api" {
		t.Fatalf("back: %+v", back)
	}
	if back.Spec["image"] != "api:1" || back.Spec["copies"] != json.Number("2") {
		t.Fatalf("spec: %#v", back.Spec)
	}
	if _, ok := back.Spec["status"]; ok {
		t.Fatal("status is not a spec field")
	}
	if back.Status == nil || back.Status.State != StateProgressing || back.Status.Summary != "1/2 ready" || back.Status.Reason != "Rolling" {
		t.Fatalf("status: %+v", back.Status)
	}
	if back.Meta == nil || !back.Meta.CreatedAt.Equal(ts) || back.Meta.ManagedBy == nil || back.Meta.ManagedBy.Node != "n1" || back.Meta.Version != 3 {
		t.Fatalf("meta: %+v", back.Meta)
	}
	// Without status and meta, neither is written.
	b, _ = json.Marshal(Object{Kind: "volume", Name: "v"})
	if string(b) != `{"kind":"volume","name":"v"}` {
		t.Fatalf("bare: %s", b)
	}
}

func TestObjectUnmarshalJSONErrors(t *testing.T) {
	var o Object
	if err := o.UnmarshalJSON([]byte(`[1]`)); err == nil {
		t.Fatal("a list is not an object")
	}
	if err := o.UnmarshalJSON([]byte(`{`)); err == nil {
		t.Fatal("broken json")
	}
	err := json.Unmarshal([]byte(`{"kind":"container","name":"x","labels":"a=b"}`), &o)
	fieldOf(t, err, "labels")
	err = json.Unmarshal([]byte(`{"kind":"container","project":7}`), &o)
	fieldOf(t, err, "project")
	// A status that does not read as one is left out, not an error.
	if err := json.Unmarshal([]byte(`{"kind":"container","name":"x","status":"odd"}`), &o); err != nil || o.Status != nil || o.Name != "x" {
		t.Fatalf("odd status: %+v %v", o, err)
	}
}

func TestKubernetesStyleInput(t *testing.T) {
	var o Object
	err := json.Unmarshal([]byte(`{"kind":"Container","metadata":{"name":"api"},"spec":{"image":"a:1","copies":2}}`), &o)
	if err != nil {
		t.Fatal(err)
	}
	if o.Kind != "container" || o.Name != "api" || o.Spec["image"] != "a:1" || len(o.Spec) != 2 {
		t.Fatalf("k8s: %+v", o)
	}
	// A name given flat wins over metadata.name.
	_ = json.Unmarshal([]byte(`{"kind":"container","name":"flat","metadata":{"name":"meta"}}`), &o)
	if o.Name != "flat" {
		t.Fatalf("name: %q", o.Name)
	}
	// spec: next to other fields stays a field (and DecodeSpec says so).
	_ = json.Unmarshal([]byte(`{"kind":"volume","name":"v","sizeMb":1,"spec":{"sizeMb":2}}`), &o)
	if _, ok := o.Spec["spec"]; !ok {
		t.Fatalf("spec kept: %+v", o.Spec)
	}
	var vs VolumeSpec
	fieldOf(t, DecodeSpec(o, &vs), "spec")
}

func TestKindsCatalog(t *testing.T) {
	ks := Kinds()
	ks[0].Name = "changed"
	ks[0].Fields = nil
	if Kinds()[0].Name != "container" || KindNames()[0] != "container" {
		t.Fatal("Kinds must return copies")
	}
	k := KindOf("  ROUTES ")
	if k == nil || k.Name != "route" {
		t.Fatalf("plural/case/space: %+v", k)
	}
	k.Name = "mutated"
	if KindOf("route").Name != "route" {
		t.Fatal("KindOf must return a copy")
	}
	for _, n := range []string{"", "s", "podss", "deploy"} {
		if KindOf(n) != nil {
			t.Errorf("%q found", n)
		}
	}
	img := KindOf("image")
	if !img.ImageNames || img.Edit {
		t.Fatalf("image: %+v", img)
	}
	prune, ok := img.Action("prune")
	if !ok || prune.Scope != ScopeKind || !prune.Write || prune.Mode != ModeCall {
		t.Fatalf("prune: %+v", prune)
	}
	svc := KindOf("service")
	var names []string
	for _, a := range svc.Actions {
		names = append(names, a.Name)
	}
	if strings.Join(names, ",") != "port-forward,request,events,attach,detach" || !svc.Create || !svc.Declarable {
		t.Fatalf("service actions: %v", names)
	}
	if a, ok := KindOf("container").Action("shell"); !ok || a.Mode != ModeTerminal {
		t.Fatalf("shell: %+v", a)
	}
	if a, ok := KindOf("container").Action("logs"); !ok || a.Mode != ModeStream || a.Write {
		t.Fatalf("logs: %+v", a)
	}
	if a, ok := KindOf("container").Action("port-forward"); !ok || a.Mode != ModeTunnel {
		t.Fatalf("port-forward: %+v", a)
	}
	if f, ok := KindOf("secret").Field("data"); !ok || !f.WriteOnly || f.Type != "map" {
		t.Fatalf("secret data: %+v", f)
	}
	if f, ok := KindOf("route").Field("to"); !ok || !f.Required {
		t.Fatalf("route to: %+v", f)
	}
	if len(KindOf("network").FieldNames()) != 0 {
		t.Fatal("network has no fields")
	}
	if _, ok := KindOf("network").NewSpec().(*NetworkSpec); !ok {
		t.Fatal("network spec type")
	}
	if _, ok := KindOf("build").NewSpec().(*BuildSpec); !ok {
		t.Fatal("build spec type")
	}
	if len(fieldOrder("nope")) != 0 || fieldOrder("volume")["sizeMb"] != 0 || fieldOrder("route")["to"] != 2 {
		t.Fatal("field order")
	}
}

func TestEnvVarJSON(t *testing.T) {
	for _, c := range []struct {
		in   EnvVar
		want string
	}{
		{EnvVar{Value: "info"}, `"info"`},
		{EnvVar{}, `""`},
		{EnvVar{Secret: "db", Key: "password"}, `{"secret":"db","key":"password"}`},
		{EnvVar{Config: "web", Key: "mode"}, `{"config":"web","key":"mode"}`},
	} {
		b, err := json.Marshal(c.in)
		if err != nil || string(b) != c.want {
			t.Errorf("%+v: %s %v, want %s", c.in, b, err, c.want)
		}
		var back EnvVar
		if err := json.Unmarshal(b, &back); err != nil || back != c.in {
			t.Errorf("%s back: %+v %v", b, back, err)
		}
	}
	var e EnvVar
	for in, want := range map[string]string{`"x"`: "x", `true`: "true", `false`: "false", `3`: "3", `2.25`: "2.25", ` 10 `: "10"} {
		e = EnvVar{}
		if err := json.Unmarshal([]byte(in), &e); err != nil || e.Value != want {
			t.Errorf("%s: %+v %v", in, e, err)
		}
	}
	e = EnvVar{Value: "keep"}
	if err := json.Unmarshal([]byte(`null`), &e); err != nil || e.Value != "keep" {
		t.Fatalf("null: %+v %v", e, err)
	}
	if err := e.UnmarshalJSON([]byte(`nope`)); err == nil {
		t.Fatal("bad json")
	}
	err := e.UnmarshalJSON([]byte(`{"secret":"db","ky":"x"}`))
	if err == nil || !strings.Contains(err.Error(), "secret|config") || !strings.Contains(err.Error(), "ky") {
		t.Fatalf("unknown key: %v", err)
	}
	if err := e.UnmarshalJSON([]byte(`[1]`)); err == nil || !strings.Contains(err.Error(), "a variable is") {
		t.Fatalf("list: %v", err)
	}
}

func TestMountJSON(t *testing.T) {
	for _, c := range []struct {
		in   Mount
		want string
	}{
		{Mount{Volume: "data", Path: "/d"}, `"data:/d"`},
		{Mount{Volume: "data", Path: "/d", ReadOnly: true}, `"data:/d:ro"`},
		{Mount{HostPath: "/srv", Path: "/s"}, `"/srv:/s"`},
		{Mount{HostPath: "/srv", Path: "/s", ReadOnly: true}, `"/srv:/s:ro"`},
	} {
		b, err := json.Marshal(c.in)
		if err != nil || string(b) != c.want {
			t.Errorf("%+v: %s %v", c.in, b, err)
		}
		if c.in.String() != strings.Trim(c.want, `"`) {
			t.Errorf("string %q", c.in.String())
		}
		var back Mount
		if err := json.Unmarshal(b, &back); err != nil || back != c.in {
			t.Errorf("%s back: %+v %v", b, back, err)
		}
	}
	var m Mount
	if err := json.Unmarshal([]byte(`{"volume":"v","path":"/p","readOnly":true}`), &m); err != nil || m != (Mount{Volume: "v", Path: "/p", ReadOnly: true}) {
		t.Fatalf("long form: %+v %v", m, err)
	}
	if err := m.UnmarshalJSON([]byte(`"unterminated`)); err == nil {
		t.Fatal("bad string")
	}
	if err := m.UnmarshalJSON([]byte(`{"volume":"v","mode":"ro"}`)); err == nil || !strings.Contains(err.Error(), `"name:/path"`) {
		t.Fatalf("unknown key: %v", err)
	}
	for _, bad := range []string{"", "a", ":/p", "a:", "a:/b:c:d", "a:/b:x"} {
		_, err := ParseMount(bad)
		ve := fieldOf(t, err, "volumes")
		if !strings.Contains(ve.Message, bad) {
			t.Errorf("%q: message %q does not quote the input", bad, ve.Message)
		}
	}
	if m, err := ParseMount(" v:/p:rw "); err != nil || m != (Mount{Volume: "v", Path: "/p"}) {
		t.Fatalf("rw: %+v %v", m, err)
	}
}

func TestPortJSON(t *testing.T) {
	for _, c := range []struct {
		in   Port
		want string
	}{
		{Port{Port: 8080}, `8080`},
		{Port{Port: 9090, Name: "metrics"}, `{"port":9090,"name":"metrics"}`},
	} {
		b, err := json.Marshal(c.in)
		if err != nil || string(b) != c.want {
			t.Errorf("%+v: %s %v", c.in, b, err)
		}
		var back Port
		if err := json.Unmarshal(b, &back); err != nil || back != c.in {
			t.Errorf("%s back: %+v %v", b, back, err)
		}
	}
	var p Port
	if err := json.Unmarshal([]byte(`" 443 "`), &p); err != nil || p.Port != 443 {
		t.Fatalf("string: %+v %v", p, err)
	}
	if err := p.UnmarshalJSON([]byte(`oops`)); err == nil {
		t.Fatal("bad json")
	}
	if err := p.UnmarshalJSON([]byte(`"http"`)); err == nil || !strings.Contains(err.Error(), `"http" is not a number`) {
		t.Fatalf("name as port: %v", err)
	}
	if err := p.UnmarshalJSON([]byte(`{"port":1,"proto":"tcp"}`)); err == nil || !strings.Contains(err.Error(), "proto") {
		t.Fatalf("unknown key: %v", err)
	}
	if err := p.UnmarshalJSON([]byte(`null`)); err == nil {
		t.Fatal("null is not a port")
	}
}

func TestDecodeSpecAndEncodeSpec(t *testing.T) {
	// A nested type error names the nested field.
	var rs RouteSpec
	err := DecodeSpec(Object{Kind: "route", Spec: map[string]any{"to": map[string]any{"port": "x"}}}, &rs)
	if ve := fieldOf(t, err, "to.port"); !strings.Contains(ve.Message, "whole number") {
		t.Fatalf("message: %v", ve)
	}
	for field, v := range map[string]any{"stripPath": "yes", "host": 1, "to": "svc"} {
		err := DecodeSpec(Object{Kind: "route", Spec: map[string]any{field: v}}, &rs)
		fieldOf(t, err, field)
	}
	var js JobSpec
	err = DecodeSpec(Object{Kind: "job", Spec: map[string]any{"command": "ls"}}, &js)
	if ve := fieldOf(t, err, "command"); ve.Message != "expected a list" {
		t.Fatalf("list: %v", ve)
	}
	err = DecodeSpec(Object{Kind: "job", Spec: map[string]any{"cpus": "x"}}, &js)
	if ve := fieldOf(t, err, "cpus"); ve.Message != "expected a number" {
		t.Fatalf("number: %v", ve)
	}
	// An unknown kind still names the field, without a hint.
	err = DecodeSpec(Object{Kind: "nope", Spec: map[string]any{"x": 1}}, &js)
	if ve := fieldOf(t, err, "x"); ve.Message != "unknown field" {
		t.Fatalf("no hint: %v", ve)
	}
	// A spec that cannot be written as JSON.
	err = DecodeSpec(Object{Kind: "job", Spec: map[string]any{"f": func() {}}}, &js)
	if err == nil {
		t.Fatal("func in spec")
	}
	// A full spec survives EncodeSpec -> Object -> DecodeSpec.
	replicas, rollback := 2, false
	in := ContainerSpec{
		Container: Container{Image: "a:1", Env: map[string]EnvVar{"A": {Value: "1"}, "S": {Secret: "s", Key: "k"}},
			Volumes: []Mount{{Volume: "v", Path: "/v", ReadOnly: true}}, CPUs: 1.5, MemoryMB: 256},
		Port: Ports{{Port: 80}, {Port: 81, Name: "m"}}, Health: &Health{Readiness: &Probe{Path: "/up", Port: 80}},
		Copies: &replicas, AutoRollback: &rollback, Strategy: "rolling",
	}
	m := EncodeSpec(in)
	if m["memoryMb"] != json.Number("256") || !reflect.DeepEqual(m["volumes"], []any{"v:/v:ro"}) {
		t.Fatalf("encoded: %#v", m)
	}
	var out ContainerSpec
	if err := DecodeSpec(Object{Kind: "container", Spec: m}, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip:\n%+v\n%+v", in, out)
	}
	if m := EncodeSpec(nil); m == nil || len(m) != 0 {
		t.Fatalf("nil spec: %#v", m)
	}
	if m := EncodeSpec(NetworkSpec{}); len(m) != 0 {
		t.Fatalf("empty spec: %#v", m)
	}
	if typeWord("int64") != "a whole number" || typeWord("int32") != "a whole number" || typeWord("struct") != "key: value pairs" {
		t.Fatal("type words")
	}
}

func TestMergeMore(t *testing.T) {
	base := map[string]any{"a": "1", "to": "svc", "env": map[string]any{"X": "1"}}
	got := Merge(base, map[string]any{
		"to":   map[string]any{"service": "api", "port": nil},
		"env":  map[string]any{"X": map[string]any{"secret": "s", "key": "k"}},
		"gone": nil,
	})
	want := map[string]any{"a": "1", "to": map[string]any{"service": "api"}, "env": map[string]any{"X": map[string]any{"secret": "s", "key": "k"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("merge: %#v", got)
	}
	// The base is left alone.
	if base["to"] != "svc" || base["env"].(map[string]any)["X"] != "1" {
		t.Fatalf("base changed: %#v", base)
	}
	if got := Merge(nil, nil); got == nil || len(got) != 0 {
		t.Fatalf("empty: %#v", got)
	}
	// A list is replaced whole, never merged.
	if got := Merge(map[string]any{"l": []any{1, 2}}, map[string]any{"l": []any{3}}); !reflect.DeepEqual(got["l"], []any{3}) {
		t.Fatalf("list: %#v", got)
	}
}

func TestDiffMore(t *testing.T) {
	before := map[string]any{
		"health":   map[string]any{"readiness": map[string]any{"path": "/", "port": json.Number("80")}},
		"cpus":     json.Number("0.5"),
		"to":       "svc",
		"command":  []any{},
		"stopped":  false,
		"memoryMb": 0,
		"labels":   map[string]any{},
		"blank":    nil,
	}
	after := map[string]any{
		"health": map[string]any{"readiness": map[string]any{"path": "/up", "port": 80.0}, "liveness": map[string]any{"path": "/"}},
		"cpus":   0.5,
		"to":     map[string]any{"service": "api"},
		"image":  "",
	}
	ch := Diff(before, after)
	got := FormatChanges(ch)
	want := `+ health.liveness: {"path":"/"}
~ health.readiness.path: "/" -> "/up"
~ to: "svc" -> {"service":"api"}
`
	if got != want {
		t.Fatalf("diff:\n%s\nwant:\n%s", got, want)
	}
	// A value that cannot be compared as JSON counts as changed.
	f := func() {}
	if d := Diff(map[string]any{"f": f}, map[string]any{"f": f}); len(d) != 1 {
		t.Fatalf("func: %v", d)
	}
	if empty(func() {}) || !empty("") || empty("x") || !empty(0) || empty(json.Number("1")) || !empty([]any{}) || !empty(map[string]any{}) || empty(true) {
		t.Fatal("empty")
	}
	if FormatChanges(nil) != "" {
		t.Fatal("no changes")
	}
	if s := FormatChanges([]Change{{Field: "x", Before: 1}}); s != "- x: 1\n" {
		t.Fatalf("removed: %q", s)
	}
}

func TestFieldValueMore(t *testing.T) {
	route := KindOf("route")
	tls, _ := route.Field("tls")
	// Enum: the error names the field and the choices.
	_, err := FieldValue(tls, []string{"maybe"})
	if ve := fieldOf(t, err, "tls"); ve.Message != "use one of auto, manual, off" {
		t.Fatalf("enum: %v", ve)
	}
	if v, err := FieldValue(tls, []string{"bad", "off"}); err != nil || v != "off" {
		t.Fatalf("last wins: %v %v", v, err)
	}
	if v, err := FieldValue(tls, []string{""}); err != nil || v != "" {
		t.Fatalf("empty clears: %v %v", v, err)
	}
	// int and number trim spaces; errors quote what was typed.
	if v, err := FieldValue(Field{Name: "n", Type: "int"}, []string{" 7 "}); err != nil || v != int64(7) {
		t.Fatalf("int: %v %v", v, err)
	}
	_, err = FieldValue(Field{Name: "n", Type: "int"}, []string{"1.5"})
	if ve := fieldOf(t, err, "n"); !strings.Contains(ve.Message, `"1.5" is not a whole number`) {
		t.Fatalf("int err: %v", ve)
	}
	_, err = FieldValue(Field{Name: "cpus", Type: "number"}, []string{"half"})
	if ve := fieldOf(t, err, "cpus"); !strings.Contains(ve.Message, `"half" is not a number`) {
		t.Fatalf("number err: %v", ve)
	}
	if v, _ := FieldValue(Field{Name: "b", Type: "bool"}, []string{"1"}); v != true {
		t.Fatal("bool 1")
	}
	_, err = FieldValue(Field{Name: "b", Type: "bool"}, []string{"maybe"})
	fieldOf(t, err, "b")
	if v, _ := FieldValue(Field{Name: "s", Type: "strings"}, []string{" a , ,b", ""}); !reflect.DeepEqual(v, []any{"a", "b"}) {
		t.Fatalf("strings: %#v", v)
	}
	// map: env reads secret:/config: references; other maps keep text.
	env := Field{Name: "env", Type: "map"}
	v, err := FieldValue(env, []string{"A=secret:db/pass", "B=config:web/mode", "C=secret:/k", "D=config:web/", "E=a=b", " F =x", "G="})
	wantEnv := map[string]any{
		"A": map[string]any{"secret": "db", "key": "pass"},
		"B": map[string]any{"config": "web", "key": "mode"},
		"C": "secret:/k", "D": "config:web/", "E": "a=b", "F": "x", "G": "",
	}
	if err != nil || !reflect.DeepEqual(v, wantEnv) {
		t.Fatalf("env: %#v %v", v, err)
	}
	args := Field{Name: "args", Type: "map"}
	if v, err := FieldValue(args, []string{"X=secret:db/pass"}); err != nil || !reflect.DeepEqual(v, map[string]any{"X": "secret:db/pass"}) {
		t.Fatalf("args: %#v %v", v, err)
	}
	for _, bad := range []string{"noequals", "=v", "  =v"} {
		_, err := FieldValue(args, []string{bad})
		if ve := fieldOf(t, err, "args"); !strings.Contains(ve.Message, "KEY=value") {
			t.Errorf("%q: %v", bad, ve)
		}
	}
	// object: JSON; anything else names the field and says to use a file.
	obj := Field{Name: "to", Type: "object"}
	if v, err := FieldValue(obj, []string{`{"service":"api","port":80}`}); err != nil || !reflect.DeepEqual(v, map[string]any{"service": "api", "port": 80.0}) {
		t.Fatalf("object: %#v %v", v, err)
	}
	_, err = FieldValue(obj, []string{"service=api"})
	if ve := fieldOf(t, err, "to"); !strings.Contains(ve.Message, "-f") {
		t.Fatalf("object err: %v", ve)
	}
	if FlagName("progressDeadlineSec") != "progress-deadline-sec" || FlagName("") != "" || FlagName("Abc") != "abc" {
		t.Fatal("flag names")
	}
	if contains(nil, "") || !contains([]string{"a"}, "a") {
		t.Fatal("contains")
	}
}

func TestSetPathMore(t *testing.T) {
	spec := map[string]any{"health": map[string]any{"liveness": map[string]any{"port": 1.0}}}
	for _, a := range []string{
		"health.readiness.path=/up",    // text: not JSON
		"health.liveness.periodSec=10", // JSON number
		"stopped=true",                 // JSON bool
		"to={\"service\":\"api\"}",     // JSON object
		"copies=null",                  // JSON null: removes it in a merge
		"host=",                        // empty text
		" image =nginx:1",              // path trimmed
		"label=a=b",                    // only the first = splits
	} {
		if err := SetPath(spec, a); err != nil {
			t.Fatalf("%q: %v", a, err)
		}
	}
	want := map[string]any{
		"health": map[string]any{
			"liveness":  map[string]any{"port": 1.0, "periodSec": 10.0},
			"readiness": map[string]any{"path": "/up"},
		},
		"stopped": true, "to": map[string]any{"service": "api"}, "copies": nil, "host": "", "image": "nginx:1", "label": "a=b",
	}
	if !reflect.DeepEqual(spec, want) {
		t.Fatalf("set:\n%#v\nwant:\n%#v", spec, want)
	}
	if got := Merge(map[string]any{"copies": 3}, spec); got["copies"] != nil {
		t.Fatal("null set removes in merge")
	}
	err := SetPath(spec, "  =1")
	if ve := fieldOf(t, err, "set"); !strings.Contains(ve.Message, "field.sub=value") {
		t.Fatalf("set err: %v", ve)
	}
}

func TestValidImageNameAndNames(t *testing.T) {
	for _, ok := range []string{"nginx", "nginx:1.27-alpine", "ghcr.io/me/app:2", "local/web:latest", "repo@sha256:abc123", "a"} {
		if err := ValidImageName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "Nginx", ":latest", "/abs", "a b", "-x", "a" + strings.Repeat("b", 255)} {
		fieldOf(t, ValidImageName(bad), "name")
	}
	if ValidImageName("a"+strings.Repeat("b", 254)) != nil {
		t.Fatal("255 chars is fine")
	}
	if ValidName(strings.Repeat("a", 63)) != nil || ValidName(strings.Repeat("a", 64)) == nil || ValidName("a-") == nil || ValidName("") == nil || ValidName("a_b") == nil {
		t.Fatal("name lengths")
	}
	fieldOf(t, ValidName("Web"), "name")
	err := ValidLabels(map[string]string{"k": strings.Repeat("v", 64)})
	if ve := fieldOf(t, err, "labels"); !strings.Contains(ve.Message, `"k"`) {
		t.Fatalf("label err: %v", ve)
	}
	if ValidLabels(nil) != nil || ValidLabels(map[string]string{"k": strings.Repeat("v", 63)}) != nil {
		t.Fatal("63 is fine")
	}
}
