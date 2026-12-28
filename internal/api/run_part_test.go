package api

import (
	"context"
	"strings"
	"testing"
)

// A person who works on one step runs the workflow up to it, or from it on
// with the data of the last run.
func TestRunPartOfAWorkflow(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	ctlServer(t).api.Engine.Start(ctx)
	if out, err := applyFile(t, `workflow: Greet
steps:
  - name: Start
    type: trigger.manual
  - name: Who
    type: core.set
    with: { fields: [ { name: who, value: Ana Lima } ] }
  - name: Greet them
    type: core.set
    with: { fields: [ { name: text, value: "Hello, {{ $json.who }}" } ] }
  - name: Never here
    type: core.stop
    with: { message: It went too far }
`); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	run := func(flags ...string) string {
		t.Helper()
		return ctlOK(t, append([]string{"workflow", "run", "Greet"}, flags...)...)
	}
	if out := run("--up-to", "Who"); !strings.Contains(out, "Ana Lima") || strings.Contains(out, "Hello") {
		t.Errorf("up to a step:\n%s", out)
	}
	if out := run("--from", "Greet them", "--up-to", "Greet them"); !strings.Contains(out, "Hello, Ana Lima") {
		t.Errorf("one step alone:\n%s", out)
	}
	for _, flag := range []string{"--from", "--up-to"} {
		if out, err := ctlCLI(t, "", "workflow", "run", "Greet", flag, "Who are you"); err == nil || !strings.Contains(err.Error()+out, `Greet them`) {
			t.Errorf("%s a step that is not there: %v\n%s", flag, err, out)
		}
	}
}
