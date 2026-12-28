package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// What is not there is named, whatever was asked of it: the person may be
// in another workspace, or may have mistyped the name.
func TestMissingResourceIsNamed(t *testing.T) {
	cliInfraServer(t, false)
	for _, args := range [][]string{
		{"domain", "show", "shop.example.com"},
		{"domain", "edit", "shop.example.com", "--set", "to=shop"},
		{"domain", "delete", "shop.example.com", "--yes"},
		{"domain", "why", "shop.example.com"},
	} {
		capiFails(t, `domain "shop.example.com" not found in this workspace`, args...)
	}
	capiFails(t, `secret "smtp" not found in this workspace`, "secret", "show", "smtp")
}

// The same for containers and jobs, and what is missing inside one that
// exists is told apart.
func TestMissingContainerIsNamed(t *testing.T) {
	f := cliInfraServer(t, true)
	for _, args := range [][]string{
		{"container", "show", "shop"},
		{"container", "why", "shop"},
		{"container", "restart", "shop"},
		{"container", "logs", "shop"},
		{"container", "exec", "shop", "--", "ls"},
		{"container", "port-forward", "shop", "0:8080"},
	} {
		capiFails(t, `container "shop" not found in this workspace`, args...)
	}
	capiFails(t, `job "report" not found in this workspace`, "job", "run", "report")
	token := f.key(t, f.admin.ID, "ci")
	base := f.server + "/api/v1/workspaces/" + f.ws + "/infra/"
	capiOK(t, "job", "create", "report", "--set", "image=busybox", "--set", "schedule=0 8 * * *")
	code, out, _ := doReq(t, "POST", base+"job/report/actions/logs", token, strings.NewReader(`{"args": {"run": "nope"}}`))
	if code != http.StatusNotFound || !strings.Contains(out, "job report has no run") {
		t.Errorf("a run that is not there: %d %s", code, out)
	}
}

// A check run changes nothing, and says so of each step that would have.
func TestCheckRunNamesWhatDidNotRun(t *testing.T) {
	f := ctlServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.api.Engine.Start(ctx)
	file := `workflow: Tell the team
steps:
  - name: Start
    type: trigger.manual
  - name: Tell them
    type: http.request
    with:
      method: POST
      url: https://api.example.com/messages
`
	ctlIn(t, file, "apply", "-f", "-")
	out := ctlOK(t, "workflow", "run", "Tell the team", "--check")
	step := regexp.MustCompile(`(?m)^  plan Tell them +not done: a check changes nothing$`)
	if !step.MatchString(out) || strings.Contains(out, "ok   Tell them") {
		t.Errorf("the step that would change something:\n%s", out)
	}
	if !regexp.MustCompile(`(?m)^  ok   Start `).MatchString(out) {
		t.Errorf("the step that ran:\n%s", out)
	}
	id := regexp.MustCompile(`Check run (\S+):`).FindStringSubmatch(out)
	if id == nil {
		t.Fatalf("no run in:\n%s", out)
	}
	if out := ctlOK(t, "workflow", "execution", "logs", id[1]); !step.MatchString(out) {
		t.Errorf("its steps afterwards:\n%s", out)
	}
	has(t, ctlOK(t, "workflow", "execution", "logs", id[1], "--step", "Tell them"), "== Tell them (not done: a check changes nothing)")

	// A step that fails is told once, by the plan.
	ctlIn(t, strings.Replace(strings.Replace(file, "Tell the team", "Tell nobody", 1), "https://api.example.com/messages", "not-an-address", 1), "apply", "-f", "-")
	out, err := ctlCLI(t, "", "workflow", "run", "Tell nobody", "--check")
	if err == nil {
		t.Fatalf("a step without an address passed:\n%s", out)
	}
	if n := strings.Count(out, "not-an-address"); n != 1 || !regexp.MustCompile(`(?m)^Tell them\n  ! `).MatchString(out) {
		t.Errorf("the error is written %d times:\n%s", n, out)
	}
}
