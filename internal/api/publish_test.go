package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// applyFile writes a workflow file and applies it with the given flags.
func applyFile(t *testing.T, yaml string, flags ...string) (string, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "flow.yaml")
	if err := os.WriteFile(p, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return ctlCLI(t, "", append([]string{"apply", "-f", p}, flags...)...)
}

func bearer(key string) map[string]string {
	if key == "" {
		return nil
	}
	return map[string]string{"Authorization": "Bearer " + key}
}

func formFlow(name, path string) string {
	return "workflow: " + name + "\nsteps:\n  - name: Ask\n    type: trigger.form\n    with: { path: " + path + ", fields: [ { name: who, label: Who } ] }\n"
}

// What is published works: a step with a needed setting empty, or without
// its connection, keeps the workflow from being published, and says so.
func TestPublishNeedsCompleteSteps(t *testing.T) {
	f := ctlServer(t)
	refused := func(name, yaml, want string) {
		t.Helper()
		out, err := applyFile(t, yaml, "--publish")
		if err == nil || !strings.Contains(err.Error()+out, want) {
			t.Errorf("%s: want a refusal with %q, got %v\n%s", name, want, err, out)
		}
	}
	refused("a form without a path", formFlow("Quotes", `""`), `step "Ask": fill in "Path"`)
	refused("an e-mail without a connection", `workflow: Tell the team
steps:
  - name: Start
    type: trigger.manual
  - name: Tell
    type: email.send
    with: { to: team@example.com, subject: Hello, text: Hi }
`, `step "Tell": choose its connection`)
	// A setting that does not count, and a step switched off, ask for nothing.
	if out, err := applyFile(t, `workflow: Complete
steps:
  - name: Start
    type: trigger.manual
  - name: Off
    type: email.send
    disabled: true
  - name: Say
    type: core.set
    with: { fields: [ { name: a, value: "1" } ] }
`, "--publish"); err != nil {
		t.Errorf("a complete workflow: %v\n%s", err, out)
	}
	// The connection is deleted after the step chose it.
	c := domain.Credential{ID: domain.NewID(), WorkspaceID: f.ws, Type: "smtp", Name: "Mail", Data: []byte("made up")}
	if err := f.st.CreateCredential(t.Context(), &c); err != nil {
		t.Fatal(err)
	}
	mail := `workflow: Tell the team
steps:
  - name: Start
    type: trigger.manual
  - name: Tell
    type: email.send
    connection: Mail
    with: { to: team@example.com, subject: Hello, text: Hi }
`
	if out, err := applyFile(t, mail, "--publish"); err != nil {
		t.Fatalf("with its connection: %v\n%s", err, out)
	}
	// Deleting it says which steps use it, and asks.
	at := f.server + "/api/v1/workspaces/" + f.ws + "/credentials/" + c.ID
	if code, body := send(t, "DELETE", at, "", bearer(f.key(t, f.admin.ID, "del"))); code != http.StatusConflict || !strings.Contains(body, "connection_used") || !strings.Contains(body, "Tell the team (Tell)") {
		t.Fatalf("in use: %d %s", code, body)
	}
	if out, err := ctlCLI(t, "", "workspace", "connection", "delete", "Mail", "--yes"); err != nil || !strings.Contains(out, "Deleted") {
		t.Fatalf("delete all the same: %v\n%s", err, out)
	}
	ctlFails(t, `step "Tell": choose its connection`, "workflow", "publish", "Tell the team")
}

// Two workflows never answer at the same address: the second is not
// published, nor switched on, and the message names the first when the person
// may see it.
func TestOneWorkflowPerAddress(t *testing.T) {
	f := ctlServer(t)
	if out, err := applyFile(t, formFlow("Quotes", "quotes"), "--publish"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := applyFile(t, formFlow("Quotes", "/quotes/"), "--publish"); err != nil {
		t.Fatalf("its own address, written another way: %v\n%s", err, out)
	}
	if out, err := applyFile(t, formFlow("Orders", "/quotes/"), "--publish"); err == nil || !strings.Contains(err.Error()+out, `the workflow "Quotes" already uses the address "quotes"`) {
		t.Fatalf("the same address: %v\n%s", err, out)
	}
	// A webhook has addresses of its own; git shares them.
	hook := func(name, kind string) string {
		return "workflow: " + name + "\nsteps:\n  - name: Call\n    type: " + kind + "\n    with: { path: quotes, secret: made-up-for-a-test }\n"
	}
	if out, err := applyFile(t, hook("Calls", "trigger.webhook"), "--publish"); err != nil {
		t.Fatalf("a webhook: %v\n%s", err, out)
	}
	if out, err := applyFile(t, hook("Code", "trigger.git"), "--publish"); err == nil || !strings.Contains(err.Error()+out, `the workflow "Calls" already uses`) {
		t.Fatalf("a git host at the webhook's address: %v\n%s", err, out)
	}
	// Twice in the same workflow.
	if out, err := applyFile(t, formFlow("Twice", "twice")+"  - name: Again\n    type: trigger.form\n    with: { path: twice, fields: [ { name: who, label: Who } ] }\n", "--publish"); err == nil || !strings.Contains(err.Error()+out, `the steps "Ask" and "Again" have the same address (twice)`) {
		t.Fatalf("twice: %v\n%s", err, out)
	}
	// Switched off, it leaves the address; switched on again, it finds it taken.
	ids := map[string]string{}
	list, err := f.st.ListWorkflows(t.Context(), f.ws, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range list {
		ids[w.Name] = w.ID
	}
	activate := func(name string, on bool) (int, string) {
		b, _ := json.Marshal(map[string]any{"active": on})
		return send(t, "POST", f.server+"/api/v1/workspaces/"+f.ws+"/workflows/"+ids[name]+"/activate", string(b), bearer(f.key(t, f.admin.ID, "test")))
	}
	if code, body := activate("Quotes", false); code != http.StatusOK {
		t.Fatalf("switch off: %d %s", code, body)
	}
	if out, err := applyFile(t, formFlow("Orders", "quotes"), "--publish"); err != nil {
		t.Fatalf("the address is free now: %v\n%s", err, out)
	}
	code, body := activate("Quotes", true)
	if code != http.StatusConflict || !strings.Contains(body, `"address_taken_by"`) || !strings.Contains(body, "Orders") {
		t.Errorf("switch on: %d %s", code, body)
	}
	// Who is not a member of the other workspace is not told its name.
	other := &domain.User{ID: domain.NewID(), Email: "bruno@example.com", Name: "Bruno Reis"}
	if err := f.st.CreateUser(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	wf := domain.Workflow{ID: "wf_other", WorkspaceID: "elsewhere"}
	g := domain.Graph{Nodes: []domain.Node{{ID: "a", Name: "Ask", Type: "trigger.form", Params: map[string]any{"path": "quotes"}}}}
	if err := f.api.addressesFree(t.Context(), other.ID, wf, g); err == nil || strings.Contains(err.Error(), "Orders") || !strings.Contains(err.Error(), "another workflow already uses") {
		t.Errorf("somebody else's workflow: %v", err)
	}
}
