package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeAgy returns a provider running testdata/fake-agy.sh, with HOME
// pointing at a fresh directory where the script records what it got.
func fakeAgy(t *testing.T) (*Antigravity, string) {
	t.Helper()
	bin, err := filepath.Abs("testdata/fake-agy.sh")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	a := NewAntigravity(bin, "gemini-test-low")
	a.state = filepath.Join(home, "state")
	return a, home
}

// fakeMCP serves tools/list like capivaraflow's MCP endpoint and checks the
// bearer token.
func fakeMCP(t *testing.T, token string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"get_workflow"},{"name":"apply_patch"},{"name":"bad name"}]}}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/api/mcp/agent"
}

func TestAntigravityText(t *testing.T) {
	a, home := fakeAgy(t)
	t.Setenv("CAPIVARAFLOW_MASTER_KEY", "should-not-leak")
	t.Setenv("CAPIVARAFLOW_DATABASE_URL", "should-not-leak")
	t.Setenv("GEMINI_API_KEY", "should-not-leak")
	t.Setenv("LANG", "C.UTF-8")
	var deltas []string
	resp, err := a.Stream(context.Background(), Request{System: "be brief",
		Messages: []Message{{Role: "user", Parts: []Part{{Type: "text", Text: "say the secret-word please"}}}}},
		func(ev Event) {
			if ev.Type == "text_delta" {
				deltas = append(deltas, ev.Text)
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Message.Text() != "ok" || strings.Join(deltas, "|") != "o|k" {
		t.Errorf("text %q, deltas %q", resp.Message.Text(), deltas)
	}
	if resp.Usage.InputTokens != 602 || resp.Usage.OutputTokens != 4 {
		t.Errorf("usage %+v", resp.Usage)
	}
	args := readFile(t, filepath.Join(home, "args"))
	if strings.Contains(args, "secret-word") {
		t.Error("the prompt is on the command line")
	}
	var in struct {
		Event   string `json:"event"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, "stdin"))), &in); err != nil ||
		in.Event != "user" || !strings.Contains(in.Message.Content, "say the secret-word please") {
		t.Errorf("stdin %+v (%v)", in, err)
	}
	for _, want := range []string{"--gemini_dir\n" + filepath.Join(home, "state") + "\n", "--no-server\n",
		"--input-format\nstream-json\n", "--output-format\nstream-json\n", "--agent\ncapivaraflow\n",
		"--disable-slash-commands\n", "--sandbox\n", "--model=gemini-test-low\n", "--settings\n"} {
		if !strings.Contains(args, want) {
			t.Errorf("argument %q missing:\n%s", want, args)
		}
	}
	for _, bad := range []string{"--add-dir", "--dangerously-skip-permissions", "--continue", "-c\n", "--conversation", "--effort"} {
		if strings.Contains(args, bad) {
			t.Errorf("argument %q present:\n%s", bad, args)
		}
	}
	env := readFile(t, filepath.Join(home, "env"))
	if strings.Contains(env, "should-not-leak") || strings.Contains(env, "CAPIVARAFLOW_") {
		t.Errorf("secret env reached the child:\n%s", env)
	}
	if !strings.Contains(env, "LANG=C.UTF-8") || !strings.Contains(env, "HOME="+home) ||
		!strings.Contains(env, "AGY_CLI_DISABLE_AUTO_UPDATE=1") {
		t.Error("needed env missing")
	}
	// A text run has no MCP server and an agent without tools.
	if _, err := os.Stat(filepath.Join(home, "agents", "mcp_config.json")); !os.IsNotExist(err) {
		t.Error("a text call loads an MCP server")
	}
	agent := readFile(t, filepath.Join(home, "agents", "agents", "capivaraflow.md"))
	if !strings.Contains(agent, "excludeDefaultComponents: true") || !strings.Contains(agent, "tools: []") ||
		!strings.Contains(agent, "be brief") {
		t.Errorf("agent:\n%s", agent)
	}
	var set struct {
		ToolPermission string  `json:"toolPermission"`
		AgentMode      *string `json:"agentMode"`
		Permissions    struct {
			Deny  []string `json:"deny"`
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, "settings.json"))), &set); err != nil {
		t.Fatal(err)
	}
	if set.ToolPermission != "" || set.AgentMode == nil || *set.AgentMode != "" ||
		len(set.Permissions.Deny) != 5 || len(set.Permissions.Allow) != 0 {
		t.Errorf("settings %+v", set)
	}
	hooks := readFile(t, filepath.Join(home, "agents", "hooks.json"))
	if !strings.Contains(hooks, "run_command") || !strings.Contains(hooks, `\"decision\":\"deny\"`) {
		t.Errorf("hooks:\n%s", hooks)
	}
}

func TestAntigravityToolTurn(t *testing.T) {
	a, home := fakeAgy(t)
	url := fakeMCP(t, "tok123")
	var events []ExternalEvent
	res, err := a.Turn(context.Background(), ExternalTurn{Instructions: "sys", Prompt: "use a tool",
		MCPURL: url, MCPToken: "tok123", Model: "gemini-test-low", Effort: "high"},
		func(ev ExternalEvent) { events = append(events, ev) })
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "The workflow is empty." || res.SessionID != "new-conv-0001" {
		t.Errorf("result %+v", res)
	}
	if len(events) != 3 || events[0].Type != "session" || events[0].Text != "new-conv-0001" ||
		events[1].Type != "delta" || events[2].Type != "text" {
		t.Errorf("events %+v", events)
	}
	if res.Usage.InputTokens != 15 || res.Usage.OutputTokens != 5 {
		t.Errorf("usage %+v", res.Usage)
	}
	args := readFile(t, filepath.Join(home, "args"))
	if strings.Contains(args, "tok123") {
		t.Error("the token is on the command line")
	}
	if !strings.Contains(args, "--model=gemini-test\n") || !strings.Contains(args, "--effort=high\n") {
		t.Errorf("model and effort:\n%s", args)
	}
	var cfg struct {
		MCPServers map[string]struct {
			URL          string                     `json:"serverUrl"`
			Headers      map[string]string          `json:"headers"`
			Tools        map[string]map[string]bool `json:"tools"`
			EnabledTools []string                   `json:"enabledTools"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, "agents", "mcp_config.json"))), &cfg); err != nil {
		t.Fatal(err)
	}
	s := cfg.MCPServers["capivaraflow"]
	if len(cfg.MCPServers) != 1 || s.URL != url || s.Headers["Authorization"] != "Bearer tok123" ||
		!s.Tools["get_workflow"]["eager"] || strings.Join(s.EnabledTools, ",") != "apply_patch,get_workflow" {
		t.Errorf("mcp config %+v", cfg)
	}
	agent := readFile(t, filepath.Join(home, "agents", "agents", "capivaraflow.md"))
	if !strings.Contains(agent, "tools: []\n") || !strings.Contains(agent, "excludeDefaultComponents: true\n") ||
		!strings.Contains(agent, "\nsys\n") {
		t.Errorf("agent:\n%s", agent)
	}
	if !strings.Contains(readFile(t, filepath.Join(home, "settings.json")), `"allow":["mcp(capivaraflow/*)"]`) {
		t.Error("MCP server not allowed")
	}
	// The run's directory (workspace, token, settings) is gone.
	ws := strings.TrimSpace(readFile(t, filepath.Join(home, "pwd")))
	if _, err := os.Stat(filepath.Dir(ws)); !os.IsNotExist(err) {
		t.Errorf("the run directory was not removed: %v", err)
	}
	left, _ := filepath.Glob(filepath.Join(os.Getenv("TMPDIR"), "capivaraflow-agy-run-*"))
	if len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if fi, err := os.Stat(filepath.Join(home, "state")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("state dir: %v %v", fi, err)
	}
}

func TestAntigravityResume(t *testing.T) {
	a, home := fakeAgy(t)
	var events []ExternalEvent
	res, err := a.Turn(context.Background(), ExternalTurn{SessionID: "11111111-2222-4333-8444-555555555555", Prompt: "again"},
		func(ev ExternalEvent) { events = append(events, ev) })
	if err != nil {
		t.Fatal(err)
	}
	if res.SessionID != "11111111-2222-4333-8444-555555555555" || res.Text != "ok" {
		t.Errorf("result %+v", res)
	}
	args := readFile(t, filepath.Join(home, "args"))
	if !strings.Contains(args, "--conversation=11111111-2222-4333-8444-555555555555\n") {
		t.Errorf("args:\n%s", args)
	}
	for _, ev := range events {
		if ev.Type == "session" {
			t.Error("a resumed session was announced again")
		}
	}
	_, err = a.Turn(context.Background(), ExternalTurn{SessionID: "11111111-2222-4333-8444-555555555555", Prompt: "resume-gone"},
		func(ExternalEvent) {})
	if !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("gone session: %v", err)
	}
}

func TestAntigravityFailures(t *testing.T) {
	a, _ := fakeAgy(t)
	_, err := a.Turn(context.Background(), ExternalTurn{Prompt: "not-logged-in"}, func(ExternalEvent) {})
	if Problem(err) != ProblemAuth || !strings.Contains(err.Error(), "run `agy login` once") {
		t.Errorf("not logged in: %v (%s)", err, Problem(err))
	}
	_, err = a.Turn(context.Background(), ExternalTurn{Prompt: "quota"}, func(ExternalEvent) {})
	if Problem(err) != ProblemQuota || !strings.Contains(err.Error(), "agy usage") {
		t.Errorf("quota: %v (%s)", err, Problem(err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err = a.Turn(ctx, ExternalTurn{Prompt: "slow"}, func(ExternalEvent) {})
	if Problem(err) != ProblemSilent {
		t.Errorf("timeout: %v (%s)", err, Problem(err))
	}
	start := time.Now()
	_, err = a.Turn(context.Background(), ExternalTurn{Prompt: "builtin"}, func(ExternalEvent) {})
	if err == nil || !strings.Contains(err.Error(), "run_command") || time.Since(start) > 4*time.Second {
		t.Errorf("built-in tool: %v after %s", err, time.Since(start))
	}
	// A tool the CLI refused is no reason to stop; a final event repeating
	// the whole text is not sent twice.
	var deltas []string
	res, err := a.Turn(context.Background(), ExternalTurn{Prompt: "denied"}, func(ev ExternalEvent) {
		if ev.Type == "delta" {
			deltas = append(deltas, ev.Text)
		}
	})
	if err != nil || res.Text != "I cannot run commands." || strings.Join(deltas, "|") != "I cannot |run commands." {
		t.Errorf("denied tool: %+v %q %v", res, deltas, err)
	}
	missing := NewAntigravity(filepath.Join(t.TempDir(), "no-agy"), "")
	_, err = missing.Turn(context.Background(), ExternalTurn{Prompt: "hi"}, func(ExternalEvent) {})
	var ce *CLIError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "not found") {
		t.Errorf("not installed: %v", err)
	}
}

func TestAntigravityModels(t *testing.T) {
	a, _ := fakeAgy(t)
	l, err := a.Models(context.Background())
	if err != nil || strings.Join(l, ",") != "gemini-test-low,gemini-test-high" {
		t.Errorf("models %v %v", l, err)
	}
	missing := NewAntigravity(filepath.Join(t.TempDir(), "no-agy"), "")
	missing.state = t.TempDir()
	if l, _ := missing.Models(context.Background()); len(l) != len(agyModels) {
		t.Errorf("fallback %v", l)
	}
}

func TestAgyModelEffort(t *testing.T) {
	for _, c := range []struct{ model, effort, wantModel, wantEffort string }{
		{"gemini-4-hydrogen-low", "", "gemini-4-hydrogen-low", ""},
		{"gemini-4-hydrogen-low", "high", "gemini-4-hydrogen", "high"},
		{"gemini-4-hydrogen", "off", "gemini-4-hydrogen", "none"},
		{"", "max", "", "max"},
		{"some-model", "bogus", "some-model", ""},
	} {
		m, e := agyModelEffort(c.model, c.effort)
		if m != c.wantModel || e != c.wantEffort {
			t.Errorf("%q %q: got %q %q", c.model, c.effort, m, e)
		}
	}
}
