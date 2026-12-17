package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Antigravity drives Google's Antigravity CLI ("agy") headless, so a Google
// AI plan can power capivaraflow without an API key. Like Claude Code, it
// runs its own agent loop and reaches capivaraflow's tools through the MCP
// server.
//
// The CLI keeps its state (conversations, projects, logs, global MCP servers,
// plugins, hooks) under ~/.gemini. capivaraflow points it at a private
// directory of its own (--gemini_dir), so its runs never show up in, read or
// change the Antigravity of the user it runs as; the sign-in lives in the
// system keyring and is shared. Each run gets an empty workspace holding, in
// .agents/, a custom agent with no default tools (excludeDefaultComponents),
// the capivaraflow MCP server with the turn's one-off token, and a hook that
// denies every built-in tool. Session settings (never saved) deny shell,
// files and web on top of that, and a run that completes any other tool is
// stopped.
type Antigravity struct {
	bin   string
	model string
	// state is the private --gemini_dir; "" picks one under the user's cache.
	state string

	mu       sync.Mutex
	models   []string
	modelsAt time.Time
}

// NewAntigravity creates an Antigravity provider. bin defaults to "agy" on PATH.
func NewAntigravity(bin, model string) *Antigravity {
	if bin == "" {
		bin = "agy"
	}
	return &Antigravity{bin: bin, model: model}
}

func (a *Antigravity) Kind() string         { return "antigravity" }
func (a *Antigravity) DefaultModel() string { return a.model }

// agyModels is the fallback list when "agy models" cannot be read: the
// models every plan has. The suffix is the thinking level.
var agyModels = []string{"gemini-4-hydrogen-low", "gemini-4-hydrogen-medium", "gemini-4-hydrogen-high", "gemini-4-hydrogen-xhigh"}

// Models lists the models of the signed-in plan ("agy models"), cached for
// ten minutes, or a fallback list when the CLI cannot say.
func (a *Antigravity) Models(ctx context.Context) ([]string, error) {
	a.mu.Lock()
	if a.models != nil && time.Since(a.modelsAt) < 10*time.Minute {
		defer a.mu.Unlock()
		return append([]string(nil), a.models...), nil
	}
	a.mu.Unlock()
	list := agyModels
	if state, err := a.stateDir(); err == nil {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, a.bin, "--gemini_dir", state, "models")
		cmd.Dir = state
		cmd.Env = agyEnv(os.Environ())
		if out, err := cmd.Output(); err == nil {
			if l := parseAgyModels(out); len(l) > 0 {
				list = l
			}
		}
	}
	a.mu.Lock()
	a.models, a.modelsAt = list, time.Now()
	a.mu.Unlock()
	return append([]string(nil), list...), nil
}

// parseAgyModels reads "agy models": one "id<TAB>label" line per model.
func parseAgyModels(out []byte) []string {
	var l []string
	for _, line := range strings.Split(string(out), "\n") {
		id, _, ok := strings.Cut(line, "\t")
		if id = strings.TrimSpace(id); ok && id != "" && !strings.ContainsAny(id, " /") {
			l = append(l, id)
		}
	}
	return l
}

// agyMCPServer is the name of capivaraflow's MCP server inside Antigravity;
// its tools are called mcp_capivaraflow_<tool>.
const agyMCPServer = "capivaraflow"

// agyAgent is the custom agent each run uses.
const agyAgent = "capivaraflow"

// agyBuiltinTools are the CLI's own tools (the names its model sees, and
// those its stream-json init event lists). The agent has none of them
// (excludeDefaultComponents) but for manage_task, which the CLI always adds;
// the hook denies them all, in case a release brings one back.
var agyBuiltinTools = []string{
	"ask_custom_permission", "ask_permission", "ask_question",
	"browser_click_element", "browser_drag_pixel_to_pixel", "browser_get_dom", "browser_get_network_request",
	"browser_input", "browser_list_network_requests", "browser_mouse_down", "browser_mouse_up",
	"browser_move_mouse", "browser_press_key", "browser_refresh_page", "browser_resize_window",
	"browser_scroll", "browser_scroll_dom", "browser_select_option", "browser_subagent",
	"capture_browser_console_logs", "capture_browser_screenshot", "click_browser_pixel", "command_status",
	"define_subagent", "delete_knowledge", "edit_file", "execute_browser_javascript", "find_by_name",
	"generate_image", "grep_search", "invoke_subagent", "list_browser_pages", "list_dir", "list_permissions",
	"list_plugin_accounts", "manage_inbox", "manage_subagents", "manage_task",
	"multi_replace_file_content", "notebook_edit", "notebook_execution", "open_browser_url",
	"read_browser_page", "read_file", "read_url_content", "replace_file_content", "run_command",
	"run_workflow", "schedule", "search_marketplace", "search_web", "sed_file", "send_command_input",
	"send_message", "swarm", "update_steps", "view_file", "wait", "wait_5_seconds", "write_file", "write_to_file",
}

// agyToolAllowed says whether a run may finish a tool step: capivaraflow's
// MCP tools, and the MCP resource tools, which the CLI scopes to the
// servers the agent has (only capivaraflow's).
func agyToolAllowed(name string) bool {
	return strings.HasPrefix(name, "mcp_"+agyMCPServer+"_") || name == "list_resources" || name == "read_resource"
}

// agyEnvKeep are the variables the CLI may need from the server's
// environment; everything else (CAPIVARAFLOW_*, API keys, database
// addresses) stays out of the child. DBUS_SESSION_BUS_ADDRESS reaches the
// system keyring, where the sign-in is kept.
var agyEnvKeep = []string{
	"HOME", "USER", "LOGNAME", "PATH", "SHELL", "LANG", "LANGUAGE", "TZ", "TMPDIR", "TERM",
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR",
	"DBUS_SESSION_BUS_ADDRESS",
	"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR",
}

// agyEnv returns the child's environment: the allow-listed variables of env
// and the switch that keeps the CLI from updating itself.
func agyEnv(env []string) []string {
	keep := map[string]bool{}
	for _, k := range agyEnvKeep {
		keep[k] = true
	}
	var out []string
	for _, kv := range env {
		k, _, ok := strings.Cut(kv, "=")
		if ok && (keep[k] || strings.HasPrefix(k, "LC_")) {
			out = append(out, kv)
		}
	}
	return append(out, "AGY_CLI_DISABLE_AUTO_UPDATE=1")
}

// stateDir is the CLI's private --gemini_dir: conversations live there, so
// it must outlive a restart (losing it only loses the sessions).
func (a *Antigravity) stateDir() (string, error) {
	d := a.state
	if d == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		d = filepath.Join(base, "capivaraflow", "antigravity")
	}
	if !filepath.IsAbs(d) { // the CLI resolves a relative one against $HOME
		abs, err := filepath.Abs(d)
		if err != nil {
			return "", err
		}
		d = abs
	}
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", err
	}
	return d, nil
}

// agyEfforts are the thinking levels of --effort; capivaraflow's "off" is
// "none".
var agyEfforts = map[string]string{"off": "none", "none": "none", "low": "low", "medium": "medium",
	"high": "high", "xhigh": "xhigh", "max": "max"}

// agyModelEffort splits the model and effort flags. Model names carry a
// level ("gemini-4-hydrogen-low") that the CLI refuses together with
// --effort, so a chosen effort replaces it.
func agyModelEffort(model, effort string) (string, string) {
	e, ok := agyEfforts[effort]
	if !ok {
		return model, ""
	}
	if i := strings.LastIndex(model, "-"); i > 0 {
		if _, level := agyEfforts[model[i+1:]]; level {
			model = model[:i]
		}
	}
	return model, e
}

// agyArgs builds the command line of one run. The prompt is not on it: it
// goes on stdin as a stream-json message.
func agyArgs(t ExternalTurn, model, effort, state, settings string) []string {
	args := []string{
		"--gemini_dir", state, // private state: not the Antigravity of the user it runs as
		"--no-server", // an embedded server for this run, never the shared one
		"--input-format", "stream-json", "--output-format", "stream-json",
		"--agent", agyAgent,
		"--settings", settings,
		"--disable-slash-commands",
		"--sandbox",
	}
	// Values a person or a stored message chose are joined to their flag, so
	// one starting with "-" can never be read as another flag.
	if t.SessionID != "" {
		args = append(args, "--conversation="+t.SessionID)
	}
	if model != "" {
		args = append(args, "--model="+model)
	}
	if effort != "" {
		args = append(args, "--effort="+effort)
	}
	return args
}

var agyToolName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// agyListTools asks capivaraflow's MCP endpoint, with the turn's token, for
// the names of its tools, so they can be loaded up front (eager). A lazy MCP
// tool would need the agent to read its schema from a file, a tool it does
// not have.
func agyListTools(ctx context.Context, url, token string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url,
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("MCP tools/list: %s", resp.Status)
	}
	var out struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("MCP tools/list: %w", err)
	}
	if out.Error != nil {
		return nil, fmt.Errorf("MCP tools/list: %s", out.Error.Message)
	}
	var names []string
	for _, t := range out.Result.Tools {
		if agyToolName.MatchString(t.Name) {
			names = append(names, t.Name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// writeAgyRun writes one run's files into a new private directory, removed
// by the caller: the workspace the CLI runs in (ws/) with its .agents/
// customizations, and the session settings beside it (outside the
// workspace). The CLI reads the workspace's customizations again on every
// run, so a resumed conversation gets the new token. tools are capivaraflow's MCP tools, none for a text-only run.
func writeAgyRun(t ExternalTurn, tools []string) (dir, ws, settings string, err error) {
	dir, err = os.MkdirTemp("", "capivaraflow-agy-run-")
	if err != nil {
		return "", "", "", err
	}
	ws = filepath.Join(dir, "ws")
	agents := filepath.Join(ws, ".agents")
	if err = os.MkdirAll(filepath.Join(agents, "agents"), 0o700); err != nil {
		return dir, "", "", err
	}
	write := func(path string, b []byte) {
		if err == nil {
			err = os.WriteFile(path, b, 0o600)
		}
	}

	// The agent: capivaraflow's prompt replaces the CLI's own, and
	// excludeDefaultComponents drops the default tools. Its tools list names
	// only built-in tools, so it stays empty: the MCP tools come from the
	// workspace's mcp_config.json, loaded up front (eager).
	var ag strings.Builder
	ag.WriteString("---\nname: " + agyAgent + "\ndescription: capivaraflow workflow assistant\n")
	ag.WriteString("mainAgent: true\nsubagent: false\nexcludeDefaultComponents: true\ncommandExecutionPolicy: \"off\"\ntools: []\n")
	ag.WriteString("---\n")
	instr := strings.TrimSpace(t.Instructions)
	if instr == "" {
		instr = "You are a helpful assistant."
	}
	ag.WriteString(instr + "\n")
	write(filepath.Join(agents, "agents", agyAgent+".md"), []byte(ag.String()))

	// Every built-in tool is denied before it runs, whatever else allows it.
	hooks := map[string]any{"capivaraflow-only-mcp": map[string]any{"PreToolUse": []any{map[string]any{
		"matcher": "^(" + strings.Join(agyBuiltinTools, "|") + ")$",
		"hooks": []any{map[string]any{"type": "command", "timeout": 10,
			"command": `echo '{"decision":"deny","reason":"capivaraflow allows only its own MCP tools"}'`}},
	}}}}
	b, _ := json.Marshal(hooks)
	write(filepath.Join(agents, "hooks.json"), b)

	if len(tools) > 0 {
		eager := map[string]any{}
		for _, n := range tools {
			eager[n] = map[string]bool{"eager": true}
		}
		cfg := map[string]any{"mcpServers": map[string]any{agyMCPServer: map[string]any{
			"serverUrl":      t.MCPURL,
			"headers":        map[string]string{"Authorization": "Bearer " + t.MCPToken},
			"tools":          eager,
			"enabledTools":   tools,
			"timeoutSeconds": 1800, // a tool may wait on a person's approval
		}}}
		b, _ = json.Marshal(cfg)
		write(filepath.Join(agents, "mcp_config.json"), b)
	}

	// Session-only settings (--settings is never saved): the default mode
	// (anything not allowed needs an approval, which headless runs refuse),
	// shell, files and web denied, and only capivaraflow's MCP server
	// allowed. (toolPermission "strict" would refuse the MCP tools too.)
	allow := []string{}
	if len(tools) > 0 {
		allow = append(allow, "mcp("+agyMCPServer+"/*)")
	}
	set := map[string]any{
		"trustedWorkspaces":       []string{ws},
		"agentMode":               "",
		"enableTerminalSandbox":   true,
		"allowNonWorkspaceAccess": false,
		"disableSlashCommands":    true,
		"showTips":                false,
		"showFeedbackSurvey":      false,
		"permissions": map[string]any{
			"deny":  []string{"command(*)", "read_file(*)", "write_file(*)", "read_url(*)", "execute_url(*)"},
			"allow": allow,
		},
	}
	b, _ = json.Marshal(set)
	settings = filepath.Join(dir, "settings.json")
	write(settings, b)
	return dir, ws, settings, err
}

// Turn runs one turn of the Antigravity CLI with the prompt on stdin and
// translates its stream-json events. Besides the ExternalAgent events it
// sends "delta" events with pieces of text as they arrive.
func (a *Antigravity) Turn(ctx context.Context, t ExternalTurn, onEvent func(ExternalEvent)) (ExternalResult, error) {
	res := ExternalResult{SessionID: t.SessionID}
	if _, err := exec.LookPath(a.bin); err != nil {
		return res, &CLIError{Provider: "antigravity",
			Msg: "Antigravity CLI (agy) not found: install it on the server and run `agy login` once"}
	}
	state, err := a.stateDir()
	if err != nil {
		return res, fmt.Errorf("antigravity: %w", err)
	}
	var tools []string
	if t.MCPURL != "" {
		if tools, err = agyListTools(ctx, t.MCPURL, t.MCPToken); err != nil {
			return res, fmt.Errorf("antigravity: %w", err)
		}
	}
	dir, ws, settings, err := writeAgyRun(t, tools)
	if dir != "" {
		defer os.RemoveAll(dir)
	}
	if err != nil {
		return res, fmt.Errorf("antigravity: %w", err)
	}
	model := t.Model
	if model == "" {
		model = a.model
	}
	model, effort := agyModelEffort(model, t.Effort)
	in, _ := json.Marshal(map[string]any{"event": "user", "message": map[string]string{"content": t.Prompt}})

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(runCtx, a.bin, agyArgs(t, model, effort, state, settings)...)
	cmd.Dir = ws
	cmd.Env = agyEnv(os.Environ())
	cmd.Stdin = bytes.NewReader(append(in, '\n'))
	cmd.WaitDelay = time.Second // a child left behind must not hold the turn open
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return res, err
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return res, &CLIError{Provider: "antigravity",
				Msg: "Antigravity CLI (agy) not found: install it on the server and run `agy login` once"}
		}
		return res, fmt.Errorf("antigravity: %w", err)
	}

	var (
		texts     []string
		step      = -1 // the agent_response step being streamed
		cur       strings.Builder
		final     *agyResult
		forbidden string
		plain     []string
	)
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			texts = append(texts, s)
			onEvent(ExternalEvent{Type: "text", Text: s})
		}
		cur.Reset()
		step = -1
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		ev, ok := parseAgyEvent(sc.Bytes())
		if !ok {
			if l := strings.TrimSpace(sc.Text()); l != "" && len(plain) < 20 {
				plain = append(plain, l)
			}
			continue
		}
		switch ev.kind {
		case "init":
			if t.SessionID == "" && ev.conversation != "" {
				res.SessionID = ev.conversation
				onEvent(ExternalEvent{Type: "session", Text: ev.conversation})
			}
		case "text":
			if step != ev.step {
				flush()
				step = ev.step
			}
			if d := ev.text; d != "" {
				if ev.done && cur.Len() > 0 && strings.HasPrefix(d, cur.String()) {
					d = d[cur.Len():] // a final event repeating the whole text
				}
				cur.WriteString(d)
				if d != "" {
					onEvent(ExternalEvent{Type: "delta", Text: d})
				}
			}
			if ev.done {
				flush()
			}
		case "tool":
			flush()
			if ev.done && !agyToolAllowed(ev.tool) && forbidden == "" {
				// Never expected: the agent has no such tool, and the hook
				// and the permission rules refuse it. Stop the run rather
				// than let it go on.
				forbidden = ev.tool
				stop()
			}
		case "result":
			flush()
			final = ev.result
		}
	}
	flush()
	err = cmd.Wait()
	if final != nil && final.Response != "" && len(texts) == 0 {
		texts = append(texts, strings.TrimSpace(final.Response))
		onEvent(ExternalEvent{Type: "text", Text: texts[0]})
	}
	res.Text = strings.Join(texts, "\n\n")
	if final != nil && final.Usage != nil {
		res.Usage = Usage{InputTokens: final.Usage.Input + final.Usage.CacheRead,
			OutputTokens: final.Usage.Output + final.Usage.Thinking}
	}
	if forbidden != "" {
		return res, &CLIError{Provider: "antigravity", Problem: ProblemRequest,
			Msg: "the agent tried the built-in tool " + forbidden + ", which capivaraflow does not allow; the run was stopped"}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return res, &CLIError{Provider: "antigravity", Problem: ProblemSilent,
			Msg: fmt.Sprintf("no answer within %s", time.Since(start).Round(time.Second))}
	}
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	out := strings.TrimSpace(strings.Join(plain, "\n") + "\n" + stderr.String())
	msg := ""
	if final != nil && final.Status != "" && final.Status != "SUCCESS" {
		msg = final.Error
		if msg == "" {
			msg = "the run ended with status " + final.Status
		}
		if final.Finished == "print_timeout" {
			return res, &CLIError{Provider: "antigravity", Problem: ProblemSilent, Msg: msg}
		}
	}
	if msg == "" && err != nil {
		msg = agyErrorLine(out)
		if msg == "" {
			msg = err.Error()
		}
	}
	if msg == "" {
		return res, nil
	}
	if t.SessionID != "" && strings.Contains(msg+"\n"+out, "not found") &&
		strings.Contains(msg+"\n"+out, `conversation "`) {
		return res, fmt.Errorf("antigravity: %w: %s", ErrSessionNotFound, t.SessionID)
	}
	return res, agyFailure(msg, out)
}

// agyErrorLine picks the most telling line of the CLI's diagnostics: the
// AGY_ERROR summary, then an "error:" line, then the last line.
func agyErrorLine(out string) string {
	lines := strings.Split(out, "\n")
	for _, l := range lines {
		if j, ok := strings.CutPrefix(strings.TrimSpace(l), "AGY_ERROR:"); ok {
			var e struct {
				Short string `json:"short_error"`
			}
			if json.Unmarshal([]byte(strings.TrimSpace(j)), &e) == nil && e.Short != "" {
				return e.Short
			}
		}
	}
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if low := strings.ToLower(l); strings.HasPrefix(low, "error:") {
			return strings.TrimSpace(l[len("error:"):])
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			if len(l) > 600 {
				l = l[:600]
			}
			return l
		}
	}
	return ""
}

// agyFailure maps a failed run to an error whose Problem the screen can
// explain.
func agyFailure(msg, out string) error {
	low := strings.ToLower(msg + "\n" + out)
	e := &CLIError{Provider: "antigravity", Msg: msg}
	switch {
	case strings.Contains(low, "authentication required") || strings.Contains(low, "not logged in") ||
		strings.Contains(low, "not signed in") || strings.Contains(low, "agy login") ||
		strings.Contains(low, "unauthenticated"):
		e.Problem = ProblemAuth
		e.Msg = "not signed in: run `agy login` once on the server, as the user capivaraflow runs as (" + msg + ")"
	case strings.Contains(low, "quota") || strings.Contains(low, "resource_exhausted") ||
		strings.Contains(low, "resource exhausted") || strings.Contains(low, "usage limit") ||
		strings.Contains(low, "credits"):
		e.Problem = ProblemQuota
		e.Msg = "the plan's quota was reached; `agy usage` shows it (" + msg + ")"
	case strings.Contains(low, "not recognized as a known model") || strings.Contains(low, "not supported for model") ||
		strings.Contains(low, "conflicts with --effort") || strings.Contains(low, "invalid model"):
		e.Problem = ProblemModel
	case strings.Contains(low, "rate limit") || strings.Contains(low, "too many requests") || strings.Contains(low, " 429"):
		e.Problem = ProblemRateLimit
	case strings.Contains(low, "overloaded") || strings.Contains(low, "unavailable") || strings.Contains(low, " 503"):
		e.Problem = ProblemOverloaded
	}
	return e
}

type agyResult struct {
	Conversation string `json:"conversation_id"`
	Status       string `json:"status"`
	Response     string `json:"response"`
	Error        string `json:"error"`
	Finished     string `json:"finished_reason"`
	Usage        *struct {
		Input     int `json:"input_tokens"`
		Output    int `json:"output_tokens"`
		Thinking  int `json:"thinking_tokens"`
		CacheRead int `json:"cache_read_tokens"`
	} `json:"usage"`
}

type agyEvent struct {
	kind         string // init | text | tool | result | other
	conversation string
	step         int
	text         string
	done         bool
	tool         string
	result       *agyResult
}

// parseAgyEvent reads one line of "agy --output-format stream-json".
func parseAgyEvent(line []byte) (agyEvent, bool) {
	var raw struct {
		Event        string `json:"event"`
		Conversation string `json:"conversation_id"`
		Step         *struct {
			Index    int    `json:"step_index"`
			State    string `json:"state"`
			Type     string `json:"step_type"`
			Tool     string `json:"tool_name"`
			Delta    string `json:"text_delta"`
			Subagent *struct {
				Subagents []json.RawMessage `json:"subagents"`
			} `json:"subagent_info"`
		} `json:"step_update"`
		Result *agyResult `json:"result"`
	}
	if json.Unmarshal(line, &raw) != nil || raw.Event == "" {
		return agyEvent{}, false
	}
	ev := agyEvent{kind: "other", conversation: raw.Conversation}
	switch raw.Event {
	case "init":
		ev.kind = "init"
	case "step_update":
		if raw.Step == nil {
			break
		}
		ev.step = raw.Step.Index
		switch raw.Step.Type {
		case "agent_response":
			ev.kind, ev.text, ev.done = "text", raw.Step.Delta, raw.Step.State == "DONE"
		case "tool":
			ev.kind, ev.tool, ev.done = "tool", raw.Step.Tool, raw.Step.State == "DONE"
		}
	case "result":
		ev.kind, ev.result = "result", raw.Result
		if raw.Result == nil {
			ev.result = &agyResult{}
		}
	}
	return ev, true
}

// Stream lets workflow AI nodes use Antigravity for plain completions (no
// tools), with the text streamed as it arrives.
func (a *Antigravity) Stream(ctx context.Context, req Request, onEvent func(Event)) (*Response, error) {
	ctx, cancel := context.WithTimeout(ctx, claudeTextTimeout)
	defer cancel()
	return externalStream(ctx, a, "antigravity", req, onEvent)
}
