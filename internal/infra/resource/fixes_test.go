package resource

import (
	"errors"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// Fields a kind does not know are written after its own.
func TestUnknownFieldsGoLast(t *testing.T) {
	out, err := EncodeYAML(Object{Kind: "volume", Name: "data", Spec: map[string]any{"sizeMb": 5, "alpha": "a"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Index(string(out), "sizeMb") > strings.Index(string(out), "alpha") {
		t.Fatalf("order:\n%s", out)
	}
}

// Status and meta in a file use the API's names and leave empty ones out.
func TestStatusYAMLUsesAPINames(t *testing.T) {
	out, err := EncodeYAML(Object{Kind: "volume", Name: "data", Status: &Status{State: StateReady}, Meta: &Meta{Owner: "deployment/x"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "state: ready") || !strings.Contains(string(out), "owner: deployment/x") || strings.Contains(string(out), "reason") || strings.Contains(string(out), "managedby") {
		t.Fatalf("%s", out)
	}
}

// A JSON list must say what each item is too; null labels are empty; a
// Kubernetes file's metadata labels are read.
func TestDecodeChecks(t *testing.T) {
	if _, err := Decode([]byte(`[{"name":"x"}]`)); err == nil || !strings.Contains(err.Error(), "kind:") {
		t.Fatalf("list without kind: %v", err)
	}
	objs, err := Decode([]byte("kind: volume\nname: x\nlabels: {a: }\n"))
	if err != nil || objs[0].Labels["a"] != "" {
		t.Fatalf("%v %v", objs, err)
	}
	objs, err = Decode([]byte("kind: volume\nlabels: {a: flat}\nmetadata: {name: y, labels: {a: k8s, b: c}}\n"))
	if err != nil || objs[0].Name != "y" || objs[0].Labels["b"] != "c" || objs[0].Labels["a"] != "flat" {
		t.Fatalf("%+v %v", objs, err)
	}
	if _, err := Decode([]byte("kind: volume\nmetadata: {name: y, labels: {b: c}}\n")); err != nil {
		t.Fatal(err)
	}
}

// A value a spec type's own reader refuses names its field, and a nested
// unknown key gets no list of the kind's fields.
func TestSpecErrorsNameTheField(t *testing.T) {
	var spec DeploymentSpec
	err := DecodeSpec(Object{Kind: "deployment", Spec: map[string]any{"image": "x", "ports": []any{"http"}}}, &spec)
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || ve.Field != "ports" {
		t.Fatalf("%#v", err)
	}
	var rs RouteSpec
	err = DecodeSpec(Object{Kind: "route", Spec: map[string]any{"host": "a.example.com", "to": map[string]any{"servce": "x"}}}, &rs)
	if err == nil || strings.Contains(err.Error(), "route takes") {
		t.Fatalf("%v", err)
	}
	var p Port
	if err := p.UnmarshalJSON([]byte("8080.5")); err == nil {
		t.Fatal("a fractional port")
	}
}

// The changes of an edit need not say their kind.
func TestDecodeAs(t *testing.T) {
	objs, err := DecodeAs([]byte("replicas: 3\n"), "deployment")
	if err != nil || objs[0].Kind != "deployment" || objs[0].Spec["replicas"] != 3 {
		t.Fatalf("%+v %v", objs, err)
	}
	objs, err = DecodeAs([]byte(`[{"replicas": 3}]`), "deployment")
	if err != nil || objs[0].Kind != "deployment" {
		t.Fatalf("%+v %v", objs, err)
	}
	if _, err := Decode([]byte("replicas: 3\n")); err == nil {
		t.Fatal("no kind")
	}
}

// Every field has a form section; only kinds that run containers use more
// than general.
func TestFieldSections(t *testing.T) {
	for _, k := range Kinds() {
		seen := map[string]bool{}
		for _, f := range k.Fields {
			if f.Section == "" {
				t.Fatalf("%s.%s has no section", k.Name, f.Name)
			}
			seen[f.Section] = true
		}
		runs := k.Name == "pod" || k.Name == "deployment" || k.Name == "job"
		if !runs && len(seen) > 1 {
			t.Errorf("%s: sections %v", k.Name, seen)
		}
		if runs && !seen["run"] {
			t.Errorf("%s has no run section: %v", k.Name, seen)
		}
	}
	d := KindOf("deployment")
	if f, _ := d.Field("replicas"); f.Section != "general" {
		t.Fatal(f)
	}
	if f, _ := d.Field("strategy"); f.Section != "rollout" {
		t.Fatal(f)
	}
}
