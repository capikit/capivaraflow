package agent

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"capivaraflow/internal/llm"
)

// External agents (the Codex, Claude Code, Antigravity and OpenCode CLIs) run their own
// loop and reach the assistant's tools through a small MCP server (streamable
// HTTP, JSON responses). Each turn gets a one-off bearer token bound to its run, so
// the tools act only on that workflow and conversation, with the same mode
// rules and approval prompts as the built-in loop.

// SetMCPURL sets the URL where external agents reach the MCP endpoint.
func (a *Agent) SetMCPURL(u string) { a.mcpURL = u }

// SetPublicURL tells the assistant where people reach this server
// (https://flows.example.com), so the links it hands out are whole and it
// never has to guess a domain. It is asked for each link, as an administrator
// may give the server a domain while it runs.
func (a *Agent) SetPublicURL(url func() string) { a.publicURL = url }

// address is where people reach this server ("" when nobody said).
func (a *Agent) address() string {
	if a.publicURL == nil {
		return ""
	}
	return strings.TrimSuffix(a.publicURL(), "/")
}

// link is the whole address of a path on this server.
func (a *Agent) link(path string) string { return a.address() + path }

type mcpBinding struct {
	r  *run
	mu sync.Mutex // tool calls of one turn run one at a time
}

func (a *Agent) bindMCP(r *run) (string, func()) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := hex.EncodeToString(b)
	a.mu.Lock()
	a.mcp[tok] = &mcpBinding{r: r}
	a.mu.Unlock()
	return tok, func() {
		a.mu.Lock()
		delete(a.mcp, tok)
		a.mu.Unlock()
	}
}

func (a *Agent) mcpBinding(req *http.Request) *mcpBinding {
	tok, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	if !ok || tok == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, b := range a.mcp {
		if subtle.ConstantTimeCompare([]byte(k), []byte(tok)) == 1 {
			return b
		}
	}
	return nil
}

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// ServeMCP handles the MCP endpoint for external agents.
func (a *Agent) ServeMCP(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	b := a.mcpBinding(req)
	if b == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, 8<<20))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var batch []rpcMsg
	single := !strings.HasPrefix(strings.TrimSpace(string(body)), "[")
	if single {
		var m rpcMsg
		if err := json.Unmarshal(body, &m); err != nil {
			writeRPC(w, rpcError(nil, -32700, "parse error"))
			return
		}
		batch = []rpcMsg{m}
	} else if err := json.Unmarshal(body, &batch); err != nil {
		writeRPC(w, rpcError(nil, -32700, "parse error"))
		return
	}
	var out []map[string]any
	for _, m := range batch {
		if len(m.ID) == 0 { // notification
			continue
		}
		out = append(out, a.handleRPC(b, m))
	}
	if len(out) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if single {
		writeRPC(w, out[0])
		return
	}
	writeRPC(w, out)
}

func writeRPC(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func rpcError(id json.RawMessage, code int, msg string) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}}
}

func rpcResult(id json.RawMessage, res any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": res}
}

func (a *Agent) handleRPC(b *mcpBinding, m rpcMsg) map[string]any {
	switch m.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(m.Params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		return rpcResult(m.ID, map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "capivaraflow", "version": "1"},
			"instructions":    "Tools of the capivaraflow workflow builder. They act on the workflow open in the user's editor.",
		})
	case "ping":
		return rpcResult(m.ID, map[string]any{})
	case "tools/list":
		ts := b.r.tools()
		list := make([]map[string]any, len(ts))
		for i, t := range ts {
			list[i] = map[string]any{"name": t.Name, "description": t.Description, "inputSchema": t.Schema}
		}
		return rpcResult(m.ID, map[string]any{"tools": list})
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil || p.Name == "" {
			return rpcError(m.ID, -32602, "invalid params")
		}
		if p.Name != "delegate_task" { // subagents may run side by side
			b.mu.Lock()
			defer b.mu.Unlock()
		}
		out, isErr := b.r.externalCall(p.Name, p.Arguments)
		return rpcResult(m.ID, map[string]any{
			"content": []map[string]any{{"type": "text", "text": out}},
			"isError": isErr,
		})
	}
	return rpcError(m.ID, -32601, "method not found: "+m.Method)
}

// externalCall runs one tool for an external agent and records it in the
// conversation exactly like the built-in loop does.
func (r *run) externalCall(name string, args json.RawMessage) (string, bool) {
	if r.ctx.Err() != nil {
		return "the turn was stopped", true
	}
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	id := "call_" + randID()
	c := llm.Part{Type: "tool_call", ID: id, Name: name, Input: args}
	_ = r.save("assistant", []llm.Part{c}, r.extKind, "", llm.Usage{})
	r.emit("agent.tool", map[string]any{"id": id, "name": name, "status": "running"})
	out, isErr := r.call(c)
	status := "done"
	if isErr {
		status = "error"
	}
	r.emit("agent.tool", map[string]any{"id": id, "name": name, "status": status})
	res := llm.Part{Type: "tool_result", ID: id, Name: name, Content: out, IsError: isErr, Meta: r.takeSubMeta(id)}
	_ = r.save("user", []llm.Part{res}, "", "", llm.Usage{})
	return out, isErr
}

func randID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// external runs a turn on an agent with its own loop (Codex, Claude Code,
// Antigravity, OpenCode).
func (r *run) external(ext llm.ExternalAgent, info llm.Info, model string) error {
	r.extKind = info.Kind
	if r.a.mcpURL == "" {
		return fmt.Errorf("%s cannot reach capivaraflow's tools: the MCP URL is not configured", info.Kind)
	}
	hist, err := r.history()
	if err != nil {
		return err
	}
	session, prompt := externalPrompt(info.Kind, hist)
	tok, release := r.a.bindMCP(r)
	defer release()

	var mu sync.Mutex // text events and tool calls persist in order
	sessionID := session
	instructions := r.system()
	if r.sub != nil {
		instructions = r.sub.role.system()
	}
	instructions += externalNote
	onEvent := func(ev llm.ExternalEvent) {
		switch ev.Type {
		case "thinking":
			r.emit("agent.thinking", map[string]any{"text": ev.Text})
		case "session":
			mu.Lock()
			sessionID = ev.Text
			mu.Unlock()
		case "text":
			mu.Lock()
			parts := []llm.Part{{Type: "text", Text: ev.Text}}
			if sessionID != "" {
				parts = append(parts, llm.Part{Type: "session", Name: info.Kind, ID: sessionID})
			}
			mu.Unlock()
			r.emit("agent.delta", map[string]any{"text": ev.Text})
			_ = r.save("assistant", parts, info.Kind, model, llm.Usage{})
		}
	}
	res, err := ext.Turn(r.ctx, llm.ExternalTurn{SessionID: session, Instructions: instructions,
		Prompt: prompt, Model: model, Effort: r.opts.Effort, MCPURL: r.a.mcpURL, MCPToken: tok}, onEvent)
	if err != nil && session != "" && r.ctx.Err() == nil && res.Text == "" &&
		(errors.Is(err, llm.ErrSessionNotFound) || strings.Contains(err.Error(), "thread")) {
		// The saved session is gone (e.g. another machine): start over with
		// the transcript, keeping the new session's answer and id.
		_, prompt = externalPrompt("", hist)
		mu.Lock()
		sessionID = ""
		mu.Unlock()
		_, err = ext.Turn(r.ctx, llm.ExternalTurn{Instructions: instructions, Prompt: prompt,
			Model: model, Effort: r.opts.Effort, MCPURL: r.a.mcpURL, MCPToken: tok}, onEvent)
	}
	return err
}

const externalNote = `

## Tools
Your tools come from the "capivaraflow" MCP server. They are the only tools you have: there is no shell or file system to work with.`

// externalPrompt picks the session to resume and the text to send. A new
// session receives the visible transcript so far; a resumed one only the
// newest user message with its context note.
func externalPrompt(kind string, hist []llm.Message) (string, string) {
	session := ""
	if kind != "" {
		for i := len(hist) - 1; i >= 0 && session == ""; i-- {
			for _, p := range hist[i].Parts {
				if p.Type == "session" && p.Name == kind {
					session = p.ID
				}
			}
		}
	}
	last := len(hist) - 1
	lastText := func(m llm.Message) string {
		var s []string
		for _, p := range m.Parts {
			if p.Type == "text" {
				s = append(s, p.Text)
			}
		}
		return strings.Join(s, "\n")
	}
	if last < 0 {
		return "", ""
	}
	if session != "" {
		return session, lastText(hist[last])
	}
	var b strings.Builder
	if last > 0 {
		b.WriteString("<conversation_so_far>\n")
		for _, m := range hist[:last] {
			var t []string
			for _, p := range m.Parts {
				if p.Type == "text" && !p.Hidden {
					t = append(t, p.Text)
				}
			}
			if len(t) > 0 {
				fmt.Fprintf(&b, "[%s] %s\n", m.Role, strings.Join(t, "\n"))
			}
		}
		b.WriteString("</conversation_so_far>\n\n")
	}
	b.WriteString(lastText(hist[last]))
	return "", b.String()
}
