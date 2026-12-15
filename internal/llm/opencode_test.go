package llm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestParseOpenCodeEvent(t *testing.T) {
	cases := []struct {
		line string
		want openCodeEvent
	}{
		{`{"type":"step_start","sessionID":"ses_1","part":{"type":"step-start"}}`, openCodeEvent{session: "ses_1"}},
		{`{"type":"text","sessionID":"ses_1","part":{"type":"text","text":" Olá "}}`, openCodeEvent{session: "ses_1", text: "Olá"}},
		{`{"type":"step_finish","sessionID":"ses_1","part":{"type":"step-finish","tokens":{"input":11,"output":3}}}`,
			openCodeEvent{session: "ses_1", usage: Usage{InputTokens: 11, OutputTokens: 3}}},
		{`{"type":"error","sessionID":"ses_1","error":{"name":"ProviderAuthError","data":{"message":"not signed in"}}}`,
			openCodeEvent{session: "ses_1", failure: "not signed in"}},
		{`{"type":"error","error":"boom"}`, openCodeEvent{failure: "boom"}},
	}
	for _, c := range cases {
		got, ok := parseOpenCodeEvent([]byte(c.line))
		if !ok || got != c.want {
			t.Errorf("%s: got %+v", c.line, got)
		}
	}
	if _, ok := parseOpenCodeEvent([]byte("not json")); ok {
		t.Error("garbage accepted")
	}
}

func TestOpenCodeConfig(t *testing.T) {
	o := NewOpenCode("", "")
	dir, err := o.workdir("be helpful", "http://127.0.0.1:1/api/mcp/agent")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(o.base)
	b, err := os.ReadFile(filepath.Join(dir, "opencode.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Agents      map[string]struct{ System string } `json:"agents"`
		Permissions []map[string]string                `json:"permissions"`
		MCP         struct {
			Servers map[string]struct {
				URL     string            `json:"url"`
				Headers map[string]string `json:"headers"`
			} `json:"servers"`
		} `json:"mcp"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Agents["capivaraflow"].System != "be helpful" {
		t.Errorf("system prompt: %+v", cfg.Agents)
	}
	if n := len(cfg.Permissions); n != 2 || cfg.Permissions[0]["effect"] != "deny" || cfg.Permissions[1]["action"] != "capivaraflow_*" {
		t.Errorf("permissions: %+v", cfg.Permissions)
	}
	if s := cfg.MCP.Servers["capivaraflow"]; s.URL == "" || s.Headers["Authorization"] != "Bearer {env:CAPIVARAFLOW_MCP_TOKEN}" {
		t.Errorf("mcp: %+v", cfg.MCP)
	}
	if again, _ := o.workdir("be helpful", "http://127.0.0.1:1/api/mcp/agent"); again != dir {
		t.Error("same instructions should reuse the directory")
	}
	if other, _ := o.workdir("other", "http://127.0.0.1:1/api/mcp/agent"); other == dir {
		t.Error("different instructions share a directory")
	}
}
