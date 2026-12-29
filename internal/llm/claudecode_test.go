package llm

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeClaude returns a provider running testdata/fake-claude.sh, with HOME
// pointing at a fresh directory where the script records what it got.
func fakeClaude(t *testing.T) (*ClaudeCode, string) {
	t.Helper()
	bin, err := filepath.Abs("testdata/fake-claude.sh")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	c := NewClaudeCode(bin, "haiku")
	t.Cleanup(func() { os.RemoveAll(c.dir) })
	return c, home
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestClaudeCodeText(t *testing.T) {
	c, home := fakeClaude(t)
	t.Setenv("CAPIVARAFLOW_MASTER_KEY", "should-not-leak")
	t.Setenv("CAPIVARAFLOW_DATABASE_URL", "should-not-leak")
	t.Setenv("ANTHROPIC_API_KEY", "should-not-leak")
	t.Setenv("LANG", "C.UTF-8")
	var deltas []string
	resp, err := c.Stream(context.Background(), Request{System: "be brief",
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
	if !strings.Contains(readFile(t, filepath.Join(home, "stdin")), "say the secret-word please") {
		t.Error("the prompt did not reach stdin")
	}
	for _, want := range []string{"-p\n", "--tools\n\n", "--strict-mcp-config\n", "--permission-mode\ndontAsk\n",
		"--setting-sources\n\n", "--restricted\n", "--model\nhaiku\n", "--session-id\n", "--system-prompt-file\n"} {
		if !strings.Contains(args, want) {
			t.Errorf("argument %q missing:\n%s", want, args)
		}
	}
	if strings.Contains(args, "--mcp-config") || strings.Contains(args, "--allowedTools") {
		t.Error("a text call loads an MCP server")
	}
	// The account the server signs in with is nobody the model talks to.
	if system := readFile(t, filepath.Join(home, "system.md")); !strings.HasPrefix(system, "be brief\n") || !strings.Contains(system, "(userEmail)") || !strings.Contains(system, "It is not theirs") {
		t.Errorf("the instructions: %q", system)
	}
	env := readFile(t, filepath.Join(home, "env"))
	if strings.Contains(env, "should-not-leak") || strings.Contains(env, "CAPIVARAFLOW_") {
		t.Errorf("secret env reached the child:\n%s", env)
	}
	if !strings.Contains(env, "LANG=C.UTF-8") || !strings.Contains(env, "HOME="+home) {
		t.Error("needed env missing")
	}
}

func TestClaudeCodeToolTurn(t *testing.T) {
	c, home := fakeClaude(t)
	var events []ExternalEvent
	res, err := c.Turn(context.Background(), ExternalTurn{Instructions: "sys", Prompt: "use a tool",
		MCPURL: "http://127.0.0.1:1/api/mcp/agent", MCPToken: "tok123"}, func(ev ExternalEvent) { events = append(events, ev) })
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "The workflow is empty." || res.SessionID == "" {
		t.Errorf("result %+v", res)
	}
	if len(events) != 3 || events[0].Type != "session" || events[0].Text != res.SessionID ||
		events[1].Type != "thinking" || events[2].Type != "text" {
		t.Errorf("events %+v", events)
	}
	args := readFile(t, filepath.Join(home, "args"))
	if !strings.Contains(args, "--allowedTools\nmcp__capivaraflow\n") || !strings.Contains(args, "--session-id\n"+res.SessionID+"\n") {
		t.Errorf("args:\n%s", args)
	}
	if strings.Contains(args, "tok123") {
		t.Error("the token is on the command line")
	}
	var cfg struct {
		MCPServers map[string]struct {
			Type    string            `json:"type"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, "mcp.json"))), &cfg); err != nil {
		t.Fatal(err)
	}
	s := cfg.MCPServers["capivaraflow"]
	if s.Type != "http" || s.URL != "http://127.0.0.1:1/api/mcp/agent" || s.Headers["Authorization"] != "Bearer tok123" {
		t.Errorf("mcp config %+v", cfg)
	}
	path := strings.TrimSpace(readFile(t, filepath.Join(home, "mcp-path")))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the MCP config was not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Error("the run directory was not removed")
	}
}

func TestClaudeCodeResume(t *testing.T) {
	c, home := fakeClaude(t)
	var events []ExternalEvent
	res, err := c.Turn(context.Background(), ExternalTurn{SessionID: "11111111-2222-4333-8444-555555555555", Prompt: "again"},
		func(ev ExternalEvent) { events = append(events, ev) })
	if err != nil {
		t.Fatal(err)
	}
	if res.SessionID != "11111111-2222-4333-8444-555555555555" || res.Text != "ok" {
		t.Errorf("result %+v", res)
	}
	args := readFile(t, filepath.Join(home, "args"))
	if !strings.Contains(args, "--resume\n11111111-2222-4333-8444-555555555555\n") || strings.Contains(args, "--session-id") {
		t.Errorf("args:\n%s", args)
	}
	for _, ev := range events {
		if ev.Type == "session" {
			t.Error("a resumed session was announced again")
		}
	}

	_, err = c.Turn(context.Background(), ExternalTurn{SessionID: "11111111-2222-4333-8444-555555555555", Prompt: "resume-gone"},
		func(ExternalEvent) {})
	if !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("gone session: %v", err)
	}
}

func TestClaudeCodeFailures(t *testing.T) {
	c, _ := fakeClaude(t)
	_, err := c.Turn(context.Background(), ExternalTurn{Prompt: "not-logged-in"}, func(ExternalEvent) {})
	if Problem(err) != ProblemAuth || !strings.Contains(err.Error(), "`"+SignIn("claudecode")+"`") {
		t.Errorf("not logged in: %v (%s)", err, Problem(err))
	}
	_, err = c.Turn(context.Background(), ExternalTurn{Prompt: "usage-limit"}, func(ExternalEvent) {})
	if Problem(err) != ProblemQuota {
		t.Errorf("usage limit: %v (%s)", err, Problem(err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err = c.Turn(ctx, ExternalTurn{Prompt: "slow"}, func(ExternalEvent) {})
	if Problem(err) != ProblemSilent {
		t.Errorf("timeout: %v (%s)", err, Problem(err))
	}
	missing := NewClaudeCode(filepath.Join(t.TempDir(), "no-claude"), "")
	t.Cleanup(func() { os.RemoveAll(missing.dir) })
	_, err = missing.Turn(context.Background(), ExternalTurn{Prompt: "hi"}, func(ExternalEvent) {})
	var ce *CLIError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "not found") {
		t.Errorf("not installed: %v", err)
	}
}

func TestParseClaudeEventSubagent(t *testing.T) {
	ev, ok := parseClaudeEvent([]byte(`{"type":"assistant","parent_tool_use_id":"t9","message":{"content":[{"type":"text","text":"inner"}]}}`))
	if !ok || ev.text != "" {
		t.Errorf("subagent text taken as the answer: %+v", ev)
	}
	if _, ok := parseClaudeEvent([]byte("No conversation found")); ok {
		t.Error("plain text parsed as an event")
	}
}
