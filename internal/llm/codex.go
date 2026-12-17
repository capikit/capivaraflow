package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
)

// Codex drives the OpenAI Codex CLI ("codex exec"), so a ChatGPT plan can
// power capivaraflow without an API key. Codex runs its own agent loop; capivaraflow's
// tools reach it through an MCP server (see ExternalAgent). Codex's own shell,
// browser, apps and plugins are disabled: it can only use capivaraflow's tools.
type Codex struct {
	bin   string
	model string
	once  sync.Once
	dir   string

	mu       sync.Mutex
	models   []string
	modelsAt time.Time
}

// NewCodex creates a Codex provider. bin defaults to "codex" on PATH.
func NewCodex(bin, model string) *Codex {
	if bin == "" {
		bin = "codex"
	}
	return &Codex{bin: bin, model: model}
}

func (c *Codex) Kind() string         { return "codex" }
func (c *Codex) DefaultModel() string { return c.model }

// codexModels is the fallback list when "codex debug models" cannot be
// read: the models the CLI lists for ChatGPT plans, newest first. Any other
// model the plan offers may be typed too.
var codexModels = []string{
	"gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol", "gpt-6.1-terra", "gpt-6.1-sol",
	"gpt-6-astra", "gpt-6-sol", "gpt-6-luna", "gpt-5.6-luna",
}

// codexModelsTTL is how long a model list read from the CLI is reused.
const codexModelsTTL = 10 * time.Minute

// Models lists the models the CLI offers in its picker ("codex debug
// models", the CLI's model catalog refreshed for the signed-in plan), cached
// for ten minutes, or a fallback list when the CLI cannot say. The command
// only reads the catalog: it sends no prompt and changes no setting.
func (c *Codex) Models(ctx context.Context) ([]string, error) {
	c.mu.Lock()
	if c.models != nil && time.Since(c.modelsAt) < codexModelsTTL {
		defer c.mu.Unlock()
		return append([]string(nil), c.models...), nil
	}
	c.mu.Unlock()
	list := codexModels
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.bin, "debug", "models")
	cmd.Dir = c.workdir()
	cmd.Env = codexEnv(os.Environ())
	cmd.Stdin = nil
	if out, err := cmd.Output(); err == nil {
		if l := parseCodexModels(out); len(l) > 0 {
			list = l
		}
	}
	c.mu.Lock()
	c.models, c.modelsAt = list, time.Now()
	c.mu.Unlock()
	return append([]string(nil), list...), nil
}

// codexEnv is the server's environment without capivaraflow's own
// settings (CAPIVARAFLOW_*, such as the master key or a database address):
// the CLI needs its own sign-in, never the server's secrets.
func codexEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "CAPIVARAFLOW_") {
			out = append(out, kv)
		}
	}
	return out
}

// parseCodexModels reads the JSON catalog of "codex debug models": the
// models shown in the CLI's picker (visibility "list"), by priority.
func parseCodexModels(out []byte) []string {
	var cat struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
			Priority   int    `json:"priority"`
		} `json:"models"`
	}
	if json.Unmarshal(out, &cat) != nil {
		return nil
	}
	ms := cat.Models
	sort.SliceStable(ms, func(i, j int) bool { return ms[i].Priority < ms[j].Priority })
	var l []string
	seen := map[string]bool{}
	for _, m := range ms {
		id := strings.TrimSpace(m.Slug)
		if id == "" || seen[id] || strings.ContainsAny(id, " /") || (m.Visibility != "" && m.Visibility != "list") {
			continue
		}
		seen[id] = true
		l = append(l, id)
	}
	return l
}

// ExternalTurn is one user turn handed to an agent that runs its own loop.
type ExternalTurn struct {
	SessionID    string // resume this session when set
	Instructions string // system prompt, used when starting a session
	Prompt       string
	Model        string
	Effort       string // off, low, medium, high or max; "" leaves the CLI's default (used by Antigravity)
	MCPURL       string // capivaraflow tools, as a streamable HTTP MCP server
	MCPToken     string
}

// ExternalEvent is progress from an external agent.
type ExternalEvent struct {
	Type string // text | delta | thinking | session (Text holds the session id)
	Text string
}

// ExternalResult is the outcome of an external turn.
type ExternalResult struct {
	SessionID string
	Text      string
	Usage     Usage
}

// ExternalAgent is implemented by providers that run their own agent loop
// and call capivaraflow's tools over MCP instead of returning tool calls.
type ExternalAgent interface {
	Turn(ctx context.Context, t ExternalTurn, onEvent func(ExternalEvent)) (ExternalResult, error)
}

// disabledCodexFeatures removes every Codex capability that acts on this
// machine or outside capivaraflow.
var disabledCodexFeatures = []string{
	"shell_tool", "unified_exec", "apps", "plugins", "browser_use", "browser_use_external",
	"in_app_browser", "computer_use", "image_generation", "multi_agent", "memories",
	"tool_search_always_defer_mcp_tools",
}

func (c *Codex) workdir() string {
	c.once.Do(func() {
		d, err := os.MkdirTemp("", "capivaraflow-codex-")
		if err == nil {
			c.dir = d
		} else {
			c.dir = os.TempDir()
		}
	})
	return c.dir
}

// Turn runs "codex exec --json" and translates its JSONL events.
func (c *Codex) Turn(ctx context.Context, t ExternalTurn, onEvent func(ExternalEvent)) (ExternalResult, error) {
	args := []string{"exec"}
	if t.SessionID != "" {
		args = append(args, "resume", t.SessionID)
	}
	args = append(args, "--json", "--skip-git-repo-check", "--ignore-user-config",
		"-c", `approval_policy="never"`, "-c", `web_search="disabled"`)
	if t.SessionID == "" {
		args = append(args, "--sandbox", "read-only", "-C", c.workdir())
	}
	for _, f := range disabledCodexFeatures {
		args = append(args, "--disable", f)
	}
	model := t.Model
	if model == "" {
		model = c.model
	}
	if model != "" {
		args = append(args, "-m", model)
	}
	if t.MCPURL != "" {
		args = append(args,
			"-c", "mcp_servers.capivaraflow.url="+tomlString(t.MCPURL),
			"-c", `mcp_servers.capivaraflow.bearer_token_env_var="CAPIVARAFLOW_MCP_TOKEN"`,
			"-c", "mcp_servers.capivaraflow.tool_timeout_sec=7200",
			"-c", "mcp_servers.capivaraflow.startup_timeout_sec=30",
			"-c", `mcp_servers.capivaraflow.default_tools_approval_mode="approve"`)
	}
	prompt := t.Prompt
	if t.SessionID == "" && t.Instructions != "" {
		prompt = "<instructions>\n" + t.Instructions + "\n</instructions>\n\n" + prompt
	}
	args = append(args, "--", prompt)

	cmd := exec.CommandContext(ctx, c.bin, args...)
	cmd.Dir = c.workdir()
	cmd.Env = append(codexEnv(os.Environ()), "CAPIVARAFLOW_MCP_TOKEN="+t.MCPToken)
	cmd.Stdin = nil
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ExternalResult{}, err
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return ExternalResult{}, errors.New("codex CLI not found: install it and run `codex login` with your ChatGPT account")
		}
		return ExternalResult{}, fmt.Errorf("codex: %w", err)
	}
	var res ExternalResult
	res.SessionID = t.SessionID
	var texts []string
	var failure string
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var ev struct {
			Type     string `json:"type"`
			ThreadID string `json:"thread_id"`
			Message  string `json:"message"`
			Error    *struct {
				Message string `json:"message"`
			} `json:"error"`
			Item *struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
			Usage *struct {
				Input  int `json:"input_tokens"`
				Output int `json:"output_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "thread.started":
			res.SessionID = ev.ThreadID
			onEvent(ExternalEvent{Type: "session", Text: ev.ThreadID})
		case "item.completed":
			if ev.Item == nil || ev.Item.Text == "" {
				continue
			}
			switch ev.Item.Type {
			case "agent_message":
				texts = append(texts, ev.Item.Text)
				onEvent(ExternalEvent{Type: "text", Text: ev.Item.Text})
			case "reasoning":
				onEvent(ExternalEvent{Type: "thinking", Text: ev.Item.Text})
			}
		case "turn.completed":
			if ev.Usage != nil {
				res.Usage.InputTokens += ev.Usage.Input
				res.Usage.OutputTokens += ev.Usage.Output
			}
		case "turn.failed":
			if ev.Error != nil {
				failure = ev.Error.Message
			}
		case "error":
			failure = ev.Message
		}
	}
	err = cmd.Wait()
	res.Text = strings.Join(texts, "\n\n")
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	if failure != "" {
		return res, fmt.Errorf("codex: %s", failure)
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if i := strings.LastIndex(msg, "\n"); i >= 0 && len(msg) > 600 {
			msg = msg[i+1:]
		}
		return res, fmt.Errorf("codex: %v: %s", err, msg)
	}
	return res, nil
}

// Stream lets workflow AI nodes use Codex for plain completions (no tools).
func (c *Codex) Stream(ctx context.Context, req Request, onEvent func(Event)) (*Response, error) {
	return externalStream(ctx, c, "codex", req, onEvent)
}

// externalStream runs a plain completion (no tools) on an agent with its own
// loop, so workflow AI nodes can use it.
func externalStream(ctx context.Context, ext ExternalAgent, name string, req Request, onEvent func(Event)) (*Response, error) {
	if len(req.Tools) > 0 {
		return nil, fmt.Errorf("%s: tools are only available to the workflow assistant", name)
	}
	var b strings.Builder
	for _, m := range req.Messages {
		if t := m.Text(); t != "" {
			fmt.Fprintf(&b, "<%s>\n%s\n</%s>\n\n", m.Role, t, m.Role)
		}
	}
	if req.JSON {
		b.WriteString("Respond with a single JSON object and nothing else.\n")
	}
	streamed := false // an agent that sends deltas also sends the whole text after them
	res, err := ext.Turn(ctx, ExternalTurn{Instructions: req.System, Prompt: b.String(), Model: req.Model},
		func(ev ExternalEvent) {
			if onEvent == nil {
				return
			}
			switch {
			case ev.Type == "delta":
				streamed = true
				onEvent(Event{Type: "text_delta", Text: ev.Text})
			case ev.Type == "text" && !streamed:
				onEvent(Event{Type: "text_delta", Text: ev.Text})
			}
		})
	if err != nil {
		return nil, err
	}
	return &Response{Message: Message{Role: "assistant", Parts: []Part{{Type: "text", Text: res.Text}}},
		StopReason: "end_turn", Usage: res.Usage}, nil
}

func tomlString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
