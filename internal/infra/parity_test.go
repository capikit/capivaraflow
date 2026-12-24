package infra

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
)

// Every kind in the catalog has an implementation, and every action the
// catalog lists for it that is answered in one call (or streamed) reaches a
// branch of that implementation: an action in the catalog without code (or
// code without the catalog) fails here.
func TestEveryCatalogActionIsImplemented(t *testing.T) {
	m, _ := setup(t)
	for _, k := range resource.Kinds() {
		ops, kind, err := m.ops(k.Name)
		if err != nil || kind.Name != k.Name {
			t.Fatalf("%s: %v", k.Name, err)
		}
		own := kindActions(k)
		if len(own) == 0 {
			continue
		}
		ac, ok := ops.(desk.Actor)
		if !ok {
			t.Fatalf("%s lists actions but has none", k.Name)
		}
		for _, a := range own {
			if a.Mode == resource.ModeTerminal || a.Mode == resource.ModeTunnel {
				continue // connections, served by the API's own routes
			}
			obj := &resource.Object{Kind: k.Name, Name: "x", Spec: map[string]any{}}
			if a.Scope == resource.ScopeKind {
				obj = nil
			}
			err := tryAct(ac, obj, a.Name)
			if err != nil && strings.Contains(err.Error(), "unknown action") {
				t.Errorf("%s %s: in the catalog, not implemented", k.Name, a.Name)
			}
		}
	}
	// Kinds that look the resource up first cannot be reached with nothing
	// behind them: their code must still name every action in a case.
	var src strings.Builder
	files, _ := filepath.Glob("kind_*.go")
	files = append(files, "objects.go") // what needs more than one part
	parts, _ := filepath.Glob("*/*.go") // the kinds each part keeps
	files = append(files, parts...)
	for _, f := range files {
		if !strings.HasSuffix(f, "_test.go") {
			b, _ := os.ReadFile(f)
			src.Write(b)
		}
	}
	for _, k := range resource.Kinds() {
		for _, a := range kindActions(k) {
			if a.Mode == resource.ModeTerminal || a.Mode == resource.ModeTunnel {
				continue
			}
			if !regexp.MustCompile(`case [^\n]*"` + regexp.QuoteMeta(a.Name) + `"`).MatchString(src.String()) {
				t.Errorf("%s %s: no case for it in the code of the kinds", k.Name, a.Name)
			}
		}
	}
}

// tryAct runs an action on a manager with nothing behind it: reaching a
// branch that then fails (or panics on a missing engine) is enough.
func tryAct(ac desk.Actor, obj *resource.Object, action string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("reached: %v", r)
		}
	}()
	_, err = ac.Act(context.Background(), "ws", obj, action, map[string]any{}, Opts{DryRun: true})
	return err
}

// kindActions are a kind's own actions: attach and detach are the
// Manager's, the same for every kind a workflow can declare.
func kindActions(k resource.Kind) []resource.Action {
	var out []resource.Action
	for _, a := range k.Actions {
		if a.Name != "attach" && a.Name != "detach" {
			out = append(out, a)
		}
	}
	return out
}
