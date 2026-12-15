package llm

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// OpenCode drives the OpenCode CLI ("opencode run"), so any model the user
// has signed in to there (subscriptions, local models, other gateways) can
// power capivaraflow. Like Codex, OpenCode runs its own agent loop and reaches
// capivaraflow's tools through the MCP server. Each run starts a private OpenCode
// server (--standalone) with a project config written by capivaraflow: a "capivaraflow"
// agent whose system prompt is capivaraflow's, every built-in tool denied, and only
// the capivaraflow MCP tools allowed.
type OpenCode struct {
	bin   string
	model string
	once  sync.Once
	base  string
	mu    sync.Mutex
}

// NewOpenCode creates an OpenCode provider. bin defaults to "opencode" on PATH.
func NewOpenCode(bin, model string) *OpenCode {
	if bin == "" {
		bin = "opencode"
	}
	return &OpenCode{bin: bin, model: model}
}

func (o *OpenCode) Kind() string         { return "opencode" }
func (o *OpenCode) DefaultModel() string { return o.model }

// Models lists "provider/model" ids OpenCode can use with its current logins.
func (o *OpenCode) Models(ctx context.Context) ([]string, error) {
	out, err := exec.CommandContext(ctx, o.bin, "models").Output()
	if err != nil {
		return nil, nil // not fatal: the user can type a model
	}
	var models []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); strings.Contains(l, "/") && !strings.ContainsAny(l, " \t") {
			models = append(models, l)
		}
	}
	return models, nil
}

// workdir returns a directory holding the OpenCode project config for these
// instructions and MCP URL. Same inputs give the same directory, so resumed
// sessions find their project again.
func (o *OpenCode) workdir(instructions, mcpURL string) (string, error) {
	o.once.Do(func() {
		d, err := os.MkdirTemp("", "capivaraflow-opencode-")
		if err != nil {
			d = filepath.Join(os.TempDir(), "capivaraflow-opencode")
		}
		o.base = d
	})
	sum := sha256.Sum256([]byte(instructions + "\x00" + mcpURL))
	dir := filepath.Join(o.base, hex.EncodeToString(sum[:8]))
	cfg := map[string]any{
		"$schema":       "https://opencode.ai/config.json",
		"default_agent": "capivaraflow",
		"agents": map[string]any{
			"capivaraflow": map[string]any{"description": "capivaraflow assistant", "mode": "primary", "system": instructions},
		},
		// Last matching rule wins: deny everything, then allow capivaraflow's tools.
		"permissions": []map[string]string{
			{"action": "*", "resource": "*", "effect": "deny"},
			{"action": "capivaraflow_*", "resource": "*", "effect": "allow"},
		},
	}
	if mcpURL != "" {
		cfg["mcp"] = map[string]any{"servers": map[string]any{"capivaraflow": map[string]any{
			"type": "remote", "url": mcpURL, "oauth": false, "codemode": false,
			"headers": map[string]string{"Authorization": "Bearer {env:CAPIVARAFLOW_MCP_TOKEN}"},
			"timeout": map[string]int{"startup": 30000, "execution": 7200000},
		}}}
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "opencode.json")
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, b) {
		return dir, nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return "", err
	}
	return dir, os.Rename(tmp, path)
}

// Turn runs "opencode run --format json" and translates its JSONL events.
func (o *OpenCode) Turn(ctx context.Context, t ExternalTurn, onEvent func(ExternalEvent)) (ExternalResult, error) {
	dir, err := o.workdir(t.Instructions, t.MCPURL)
	if err != nil {
		return ExternalResult{}, fmt.Errorf("opencode: %w", err)
	}
	args := []string{"run", "--standalone", "--format", "json", "--agent", "capivaraflow", "--title", "capivaraflow", "--archived"}
	if t.SessionID != "" {
		args = append(args, "--session", t.SessionID)
	}
	model := t.Model
	if model == "" {
		model = o.model
	}
	if model != "" {
		args = append(args, "-m", model)
	}
	args = append(args, "--", t.Prompt)

	cmd := exec.CommandContext(ctx, o.bin, args...)
	cmd.Dir = dir
	// OpenCode finds its project from $PWD rather than the process directory.
	cmd.Env = append(os.Environ(), "PWD="+dir, "CAPIVARAFLOW_MCP_TOKEN="+t.MCPToken)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ExternalResult{}, err
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return ExternalResult{}, errors.New("opencode CLI not found: install it and sign in with `opencode auth login`")
		}
		return ExternalResult{}, fmt.Errorf("opencode: %w", err)
	}
	res := ExternalResult{SessionID: t.SessionID}
	var texts []string
	var failure string
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		ev, ok := parseOpenCodeEvent(sc.Bytes())
		if !ok {
			continue
		}
		if ev.session != "" && ev.session != res.SessionID {
			res.SessionID = ev.session
			onEvent(ExternalEvent{Type: "session", Text: ev.session})
		}
		switch {
		case ev.text != "":
			texts = append(texts, ev.text)
			onEvent(ExternalEvent{Type: "text", Text: ev.text})
		case ev.thinking != "":
			onEvent(ExternalEvent{Type: "thinking", Text: ev.thinking})
		case ev.failure != "":
			failure = ev.failure
		}
		res.Usage.InputTokens += ev.usage.InputTokens
		res.Usage.OutputTokens += ev.usage.OutputTokens
	}
	err = cmd.Wait()
	res.Text = strings.Join(texts, "\n\n")
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	if failure != "" {
		return res, fmt.Errorf("opencode: %s", failure)
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if i := strings.LastIndex(msg, "\n"); i >= 0 && len(msg) > 600 {
			msg = msg[i+1:]
		}
		return res, fmt.Errorf("opencode: %v: %s", err, msg)
	}
	return res, nil
}

type openCodeEvent struct {
	session, text, thinking, failure string
	usage                            Usage
}

// parseOpenCodeEvent reads one line of "opencode run --format json".
func parseOpenCodeEvent(line []byte) (openCodeEvent, bool) {
	var raw struct {
		Type      string          `json:"type"`
		SessionID string          `json:"sessionID"`
		Error     json.RawMessage `json:"error"`
		Part      *struct {
			Type   string `json:"type"`
			Text   string `json:"text"`
			Tokens *struct {
				Input  int `json:"input"`
				Output int `json:"output"`
			} `json:"tokens"`
		} `json:"part"`
	}
	if json.Unmarshal(line, &raw) != nil || raw.Type == "" {
		return openCodeEvent{}, false
	}
	ev := openCodeEvent{session: raw.SessionID}
	switch raw.Type {
	case "text":
		if raw.Part != nil {
			ev.text = strings.TrimSpace(raw.Part.Text)
		}
	case "reasoning":
		if raw.Part != nil {
			ev.thinking = strings.TrimSpace(raw.Part.Text)
		}
	case "step_finish":
		if raw.Part != nil && raw.Part.Tokens != nil {
			ev.usage = Usage{InputTokens: raw.Part.Tokens.Input, OutputTokens: raw.Part.Tokens.Output}
		}
	case "error":
		ev.failure = errorText(raw.Error)
		if ev.failure == "" {
			ev.failure = "the run failed"
		}
	}
	return ev, true
}

// errorText digs a message out of an error value of unknown shape.
func errorText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	if d, ok := m["data"].(map[string]any); ok {
		if v, ok := d["message"].(string); ok && v != "" {
			return v
		}
	}
	for _, k := range []string{"message", "name"} {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// Stream lets workflow AI nodes use OpenCode for plain completions (no tools).
func (o *OpenCode) Stream(ctx context.Context, req Request, onEvent func(Event)) (*Response, error) {
	return externalStream(ctx, o, "opencode", req, onEvent)
}
