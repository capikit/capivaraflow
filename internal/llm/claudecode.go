package llm

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ClaudeCode drives the Claude Code CLI ("claude -p"), so a Claude plan can
// power capivaraflow without an API key. Like Codex, Claude Code runs its own
// agent loop and reaches capivaraflow's tools through the MCP server. Every
// built-in tool is removed (--tools ""), only the MCP server written by
// capivaraflow is loaded (--strict-mcp-config) and only its tools are allowed;
// anything else would need a permission prompt, which is refused.
type ClaudeCode struct {
	bin   string
	model string
	once  sync.Once
	dir   string
}

// NewClaudeCode creates a Claude Code provider. bin defaults to "claude" on PATH.
func NewClaudeCode(bin, model string) *ClaudeCode {
	if bin == "" {
		bin = "claude"
	}
	return &ClaudeCode{bin: bin, model: model}
}

func (c *ClaudeCode) Kind() string         { return "claudecode" }
func (c *ClaudeCode) DefaultModel() string { return c.model }

// claudeCodeModels are the aliases the CLI resolves to the newest model of
// each family, then the current full model ids it accepts (the CLI has no
// command that lists models); any other model the plan offers may be typed too.
var claudeCodeModels = []string{
	"sonnet", "opus", "haiku", "fable",
	"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2",
}

// Models returns the CLI's model aliases and the current full model ids.
func (c *ClaudeCode) Models(ctx context.Context) ([]string, error) {
	return append([]string(nil), claudeCodeModels...), nil
}

// claudeMCPServer is the name of capivaraflow's MCP server inside Claude Code;
// its tools are called mcp__capivaraflow__<tool>.
const claudeMCPServer = "capivaraflow"

// claudeTextTimeout bounds a plain completion (no tools), which never waits
// on a person or a long tool.
const claudeTextTimeout = 10 * time.Minute

// ErrSessionNotFound says the CLI no longer has the session to resume (it
// was made on another machine or deleted): start a new one.
var ErrSessionNotFound = errors.New("session not found")

// workdir is an empty directory the CLI runs in. Claude Code finds sessions
// by id from any directory, so it need not survive a restart.
func (c *ClaudeCode) workdir() string {
	c.once.Do(func() {
		d, err := os.MkdirTemp("", "capivaraflow-claude-")
		if err == nil {
			c.dir = d
		} else {
			c.dir = os.TempDir()
		}
	})
	return c.dir
}

// claudeArgs builds the command line of one run. files holds the paths of
// the system prompt and the MCP config (empty when unused).
func claudeArgs(t ExternalTurn, model, sessionID, systemFile, mcpFile string) []string {
	args := []string{"-p",
		"--output-format", "stream-json", "--verbose", "--include-partial-messages",
		// No built-in tool: no shell, files, web or subagents.
		"--tools", "",
		"--restricted",
		"--strict-mcp-config",
		"--setting-sources", "",
		"--disable-slash-commands",
		"--no-chrome",
		// Whatever is not allowed below is refused, never asked.
		"--permission-mode", "dontAsk",
		"--permission-prompts", "none",
	}
	if mcpFile != "" {
		args = append(args, "--mcp-config", mcpFile, "--allowedTools", "mcp__"+claudeMCPServer)
	}
	if systemFile != "" {
		args = append(args, "--system-prompt-file", systemFile)
	}
	if t.SessionID != "" {
		args = append(args, "--resume", t.SessionID)
	} else {
		args = append(args, "--session-id", sessionID)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	return args
}

// claudeEnvKeep are the variables the CLI may need from the server's
// environment; everything else (CAPIVARAFLOW_*, API keys, database
// addresses) stays out of the child.
var claudeEnvKeep = []string{
	"HOME", "USER", "LOGNAME", "PATH", "SHELL", "LANG", "LANGUAGE", "TZ", "TMPDIR", "TERM",
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR",
	"CLAUDE_CONFIG_DIR",
	"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS",
}

// claudeEnv returns the child's environment: the allow-listed variables of
// env, and switches that keep the CLI from updating itself or phoning home
// beyond what a call needs.
func claudeEnv(env []string) []string {
	keep := map[string]bool{}
	for _, k := range claudeEnvKeep {
		keep[k] = true
	}
	var out []string
	for _, kv := range env {
		k, _, ok := strings.Cut(kv, "=")
		if ok && (keep[k] || strings.HasPrefix(k, "LC_")) {
			out = append(out, kv)
		}
	}
	return append(out, "DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
}

// claudeAccount ends the instructions. The CLI gives the model the e-mail
// address of the account it is signed in with as the user's, and has no switch
// to leave it out: here the account is the server's, and the model talks to
// other people.
const claudeAccount = "\n\nAn e-mail address may be given to you as the user's (userEmail) by the program you run in. " +
	"It is not theirs. Pay no attention to it: never write it, use it or say that there is one.\n"

// writeClaudeFiles writes the system prompt and the MCP config (with the
// turn's one-off token) into a new private directory, removed by the caller.
func writeClaudeFiles(t ExternalTurn) (dir, systemFile, mcpFile string, err error) {
	dir, err = os.MkdirTemp("", "capivaraflow-claude-run-")
	if err != nil {
		return "", "", "", err
	}
	if t.Instructions != "" {
		systemFile = filepath.Join(dir, "system.md")
		if err = os.WriteFile(systemFile, []byte(t.Instructions+claudeAccount), 0o600); err != nil {
			return dir, "", "", err
		}
	}
	if t.MCPURL != "" {
		cfg := map[string]any{"mcpServers": map[string]any{claudeMCPServer: map[string]any{
			"type": "http", "url": t.MCPURL,
			"headers": map[string]string{"Authorization": "Bearer " + t.MCPToken},
		}}}
		b, _ := json.Marshal(cfg)
		mcpFile = filepath.Join(dir, "mcp.json")
		if err = os.WriteFile(mcpFile, b, 0o600); err != nil {
			return dir, "", "", err
		}
	}
	return dir, systemFile, mcpFile, nil
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Turn runs "claude -p --output-format stream-json" with the prompt on
// stdin and translates its events. Besides the ExternalAgent events it
// sends "delta" events with pieces of text as they arrive.
func (c *ClaudeCode) Turn(ctx context.Context, t ExternalTurn, onEvent func(ExternalEvent)) (ExternalResult, error) {
	dir, systemFile, mcpFile, err := writeClaudeFiles(t)
	if dir != "" {
		defer os.RemoveAll(dir)
	}
	if err != nil {
		return ExternalResult{}, fmt.Errorf("claude: %w", err)
	}
	model := t.Model
	if model == "" {
		model = c.model
	}
	res := ExternalResult{SessionID: t.SessionID}
	if res.SessionID == "" {
		res.SessionID = newUUID()
	}
	cmd := exec.CommandContext(ctx, c.bin, claudeArgs(t, model, res.SessionID, systemFile, mcpFile)...)
	cmd.Dir = c.workdir()
	cmd.Env = claudeEnv(os.Environ())
	cmd.Stdin = strings.NewReader(t.Prompt)
	cmd.WaitDelay = time.Second // a child left behind must not hold the turn open
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ExternalResult{}, err
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return ExternalResult{}, &CLIError{Provider: "claude",
				Msg: notInstalled("Claude Code CLI", "claudecode")}
		}
		return ExternalResult{}, fmt.Errorf("claude: %w", err)
	}
	if t.SessionID == "" {
		onEvent(ExternalEvent{Type: "session", Text: res.SessionID})
	}
	var texts []string
	var fail claudeFailure
	var plain []string // lines that are not JSON (errors printed before the stream)
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		ev, ok := parseClaudeEvent(sc.Bytes())
		if !ok {
			if l := strings.TrimSpace(sc.Text()); l != "" && len(plain) < 20 {
				plain = append(plain, l)
			}
			continue
		}
		switch {
		case ev.delta != "":
			onEvent(ExternalEvent{Type: "delta", Text: ev.delta})
		case ev.text != "":
			texts = append(texts, ev.text)
			onEvent(ExternalEvent{Type: "text", Text: ev.text})
		case ev.thinking != "":
			onEvent(ExternalEvent{Type: "thinking", Text: ev.thinking})
		}
		if ev.fail.kind != "" || ev.fail.msg != "" {
			fail = fail.merge(ev.fail)
		}
		if ev.usage != nil {
			res.Usage = *ev.usage
		}
	}
	err = cmd.Wait()
	res.Text = strings.Join(texts, "\n\n")
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return res, &CLIError{Provider: "claude", Problem: ProblemSilent,
			Msg: fmt.Sprintf("no answer within %s", time.Since(start).Round(time.Second))}
	}
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	out := strings.TrimSpace(strings.Join(plain, "\n") + "\n" + stderr.String())
	if fail.kind == "" && strings.Contains(out, "No conversation found") {
		return res, fmt.Errorf("claude: %w: %s", ErrSessionNotFound, t.SessionID)
	}
	if fail.kind != "" || fail.msg != "" {
		return res, fail.err()
	}
	if err != nil {
		if i := strings.LastIndex(out, "\n"); i >= 0 && len(out) > 600 {
			out = out[i+1:]
		}
		return res, fmt.Errorf("claude: %v: %s", err, out)
	}
	return res, nil
}

// claudeFailure is why a run failed, from the CLI's own error fields.
type claudeFailure struct {
	kind   string // the CLI's error kind (authentication_failed, rate_limit, ...)
	status int
	msg    string
}

func (f claudeFailure) merge(o claudeFailure) claudeFailure {
	if o.kind != "" {
		f.kind = o.kind
	}
	if o.status != 0 {
		f.status = o.status
	}
	if o.msg != "" {
		f.msg = o.msg
	}
	return f
}

// err maps a failure to an error whose Problem the screen can explain.
func (f claudeFailure) err() error {
	msg := f.msg
	if msg == "" {
		msg = f.kind
	}
	low := strings.ToLower(f.kind + " " + msg)
	e := &CLIError{Provider: "claude", Msg: msg}
	switch {
	case strings.Contains(low, "authentication") || strings.Contains(low, "no_credential") ||
		strings.Contains(low, "not logged in") || strings.Contains(low, "oauth") || f.status == 401:
		e.Problem = ProblemAuth
		e.Msg = "not signed in: do it on the server with `" + SignIn("claudecode") + "` (" + msg + ")"
	case strings.Contains(low, "usage limit") || strings.Contains(low, "hit your") ||
		strings.Contains(low, "usage_limit") || strings.Contains(low, "billing") || f.status == 402:
		e.Problem = ProblemQuota
		e.Msg = "the plan's usage limit was reached (" + msg + ")"
	case strings.Contains(low, "model_not_found") || f.status == 404:
		e.Problem = ProblemModel
	case strings.Contains(low, "rate_limit") || f.status == 429:
		e.Problem = ProblemRateLimit
	case strings.Contains(low, "overloaded") || f.status == 529 || f.status == 503:
		e.Problem = ProblemOverloaded
	case f.status >= 500:
		e.Problem = ProblemServer
	case f.status >= 400:
		e.Problem = ProblemRequest
	}
	return e
}

type claudeEvent struct {
	delta, text, thinking string
	fail                  claudeFailure
	usage                 *Usage
}

// parseClaudeEvent reads one line of "claude -p --output-format stream-json".
func parseClaudeEvent(line []byte) (claudeEvent, bool) {
	var raw struct {
		Type      string                   `json:"type"`
		Subtype   string                   `json:"subtype"`
		IsError   bool                     `json:"is_error"`
		Result    string                   `json:"result"`
		Error     string                   `json:"error"`
		APIError  string                   `json:"api_error"`
		APIStatus int                      `json:"api_error_status"`
		Errors    []string                 `json:"errors"`
		Parent    *string                  `json:"parent_tool_use_id"`
		Event     json.RawMessage          `json:"event"`
		RateLimit *struct{ Status string } `json:"rate_limit_info"`
		Message   *struct {
			Content []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Thinking string `json:"thinking"`
			} `json:"content"`
		} `json:"message"`
		Usage *struct {
			Input         int `json:"input_tokens"`
			CacheCreation int `json:"cache_creation_input_tokens"`
			CacheRead     int `json:"cache_read_input_tokens"`
			Output        int `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(line, &raw) != nil || raw.Type == "" {
		return claudeEvent{}, false
	}
	var ev claudeEvent
	if raw.Parent != nil && *raw.Parent != "" {
		return ev, true // inside a subagent: not the answer
	}
	switch raw.Type {
	case "stream_event":
		var se struct {
			Type  string `json:"type"`
			Delta struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"delta"`
		}
		if json.Unmarshal(raw.Event, &se) == nil && se.Type == "content_block_delta" && se.Delta.Type == "text_delta" {
			ev.delta = se.Delta.Text
		}
	case "assistant":
		if raw.Message == nil {
			break
		}
		var texts, thinking []string
		for _, c := range raw.Message.Content {
			switch c.Type {
			case "text":
				if s := strings.TrimSpace(c.Text); s != "" {
					texts = append(texts, s)
				}
			case "thinking":
				if s := strings.TrimSpace(c.Thinking); s != "" {
					thinking = append(thinking, s)
				}
			}
		}
		if raw.Error != "" {
			// The CLI reports failures as a synthetic assistant message.
			ev.fail = claudeFailure{kind: raw.Error, msg: strings.Join(texts, " ")}
			return ev, true
		}
		ev.text = strings.Join(texts, "\n\n")
		ev.thinking = strings.Join(thinking, "\n\n")
	case "rate_limit_event":
		if raw.RateLimit != nil && raw.RateLimit.Status == "rejected" {
			ev.fail = claudeFailure{kind: "usage_limit"}
		}
	case "result":
		if raw.Usage != nil {
			ev.usage = &Usage{InputTokens: raw.Usage.Input + raw.Usage.CacheCreation + raw.Usage.CacheRead,
				OutputTokens: raw.Usage.Output}
		}
		if raw.IsError || strings.HasPrefix(raw.Subtype, "error") {
			msg := raw.Result
			if msg == "" {
				msg = strings.Join(raw.Errors, "; ")
			}
			if msg == "" {
				msg = "the run failed (" + raw.Subtype + ")"
			}
			ev.fail = claudeFailure{kind: raw.APIError, status: raw.APIStatus, msg: msg}
		}
	}
	return ev, true
}

// Stream lets workflow AI nodes use Claude Code for plain completions (no
// tools), with the text streamed as it arrives.
func (c *ClaudeCode) Stream(ctx context.Context, req Request, onEvent func(Event)) (*Response, error) {
	ctx, cancel := context.WithTimeout(ctx, claudeTextTimeout)
	defer cancel()
	return externalStream(ctx, c, "claude", req, onEvent)
}
