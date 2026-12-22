package native

import (
	"errors"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/nodes"
)

func intentNode(t *testing.T, typ string) nodes.Node {
	t.Helper()
	for _, n := range intentSteps() {
		if n.Descriptor().Type == typ {
			return n
		}
	}
	t.Fatalf("no step %s", typ)
	return nil
}

func runIntent(n nodes.Node, in nodes.Infra, params map[string]any) (nodes.Result, error) {
	c := newInfraCtx(n, in, params)
	c.node = domain.Node{Type: n.Descriptor().Type, Params: params}
	return n.Execute(c)
}

// Each intent is a step with plain settings; in a run it tells how to
// reach what it runs: the host name, the port, the address, where the
// password is (never the password).
func TestIntentStepsTellHowToReachWhatTheyRun(t *testing.T) {
	if len(intentSteps()) != len(resource.Intents()) {
		t.Fatal("an intent has no step")
	}
	for _, n := range intentSteps() {
		d := n.Descriptor()
		if !strings.HasPrefix(d.Type, "run.") || d.Layer != "infra" || len(d.Params) < 3 || d.AgentHints == "" {
			t.Errorf("%s: %+v", d.Type, d)
		}
	}
	engine := intentNode(t, "run.database").Descriptor().Params[1]
	if engine.Type != nodes.TOptions || len(engine.Options) != 4 {
		t.Fatalf("the engine setting: %+v", engine)
	}

	infra := &fakeInfra{objs: map[string]resource.Object{
		"deployment/shop-db": {Kind: "deployment", Name: "shop-db", Status: &resource.Status{State: "ready", Summary: "1/1"}},
		"deployment/shop":    {Kind: "deployment", Name: "shop"},
		"job/nightly":        {Kind: "job", Name: "nightly", Status: &resource.Status{State: "idle"}},
	}}
	out, err := runIntent(intentNode(t, "run.database"), infra, map[string]any{"name": "shop-db"})
	if err != nil {
		t.Fatal(err)
	}
	it := out["main"][0]
	sec, _ := it["secret"].(map[string]any)
	if it["host"] != "shop-db" || it["port"] != 5432 || it["state"] != "ready" || it["volume"] != "shop-db-data" || sec["name"] != "shop-db" || sec["key"] != "password" {
		t.Fatalf("a database's output: %v", it)
	}
	out, err = runIntent(intentNode(t, "run.api"), infra, map[string]any{"name": "shop", "image": "local/shop", "domain": "shop.example.com"})
	if err != nil || out["main"][0]["url"] != "https://shop.example.com" || out["main"][0]["port"] != 8080 {
		t.Fatalf("an API's output: %v %v", out, err)
	}
	out, err = runIntent(intentNode(t, "run.task"), infra, map[string]any{"name": "nightly", "image": "alpine:3"})
	if err != nil || out["main"][0]["kind"] != "job" || out["main"][0]["state"] != "idle" {
		t.Fatalf("a task's output: %v %v", out, err)
	}

	// Not published yet, wrong settings, no infrastructure, a failing read.
	if _, err := runIntent(intentNode(t, "run.site"), infra, map[string]any{"name": "www", "image": "x", "domain": "www.example.com"}); err == nil || !strings.Contains(err.Error(), "publish the workflow") {
		t.Fatalf("before publishing: %v", err)
	}
	if _, err := runIntent(intentNode(t, "run.api"), infra, map[string]any{"name": "shop"}); err == nil || !strings.Contains(err.Error(), "image is required") {
		t.Fatalf("a missing setting: %v", err)
	}
	if _, err := runIntent(intentNode(t, "run.api"), nil, map[string]any{"name": "shop", "image": "x"}); err == nil {
		t.Fatal("ran without infrastructure")
	}
	broken := &fakeInfra{getErr: errors.New("database is locked")}
	if _, err := runIntent(intentNode(t, "run.api"), broken, map[string]any{"name": "shop", "image": "x"}); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("a failing read: %v", err)
	}
}
