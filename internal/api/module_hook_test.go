package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/auth"
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/media"
	"capivaraflow/internal/modules"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/scheduler"
	"capivaraflow/internal/script"
	"capivaraflow/internal/store"
	"capivaraflow/internal/userdata"
	official "capivaraflow/modules"
)

// fakeLLM answers every prompt and remembers what it was asked.
type fakeLLM struct {
	mu    sync.Mutex
	calls []nodes.CompleteRequest
}

func (f *fakeLLM) Complete(_ context.Context, req nodes.CompleteRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)
	return "56", nil
}

func (f *fakeLLM) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// fakeGraph stands in for the Graph API: it keeps the bodies sent to it.
type fakeGraph struct {
	mu    sync.Mutex
	paths []string
	sent  []map[string]any
	auth  []string
}

func (g *fakeGraph) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	g.mu.Lock()
	g.paths, g.sent, g.auth = append(g.paths, r.URL.Path), append(g.sent, body), append(g.auth, r.Header.Get("Authorization"))
	n := len(g.sent)
	g.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"messaging_product":"whatsapp","contacts":[{"wa_id":%q}],"messages":[{"id":"wamid.OUT%d"}]}`, body["to"], n)
}

func (g *fakeGraph) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.sent)
}

// toServer sends every request of module steps to a local server.
type toServer struct{ base *url.URL }

func (t toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.URL.Scheme, r2.URL.Host, r2.Host = t.base.Scheme, t.base.Host, t.base.Host
	return http.DefaultTransport.RoundTrip(r2)
}

type hookFixture struct {
	st     *store.Store
	api    *Server
	server string
	ws     string
	token  string
	llm    *fakeLLM
	graph  *fakeGraph
	logs   *bytes.Buffer
}

const (
	waToken  = "tok-SECRET-0001"
	waVerify = "verify-SECRET-0002"
	waApp    = "app-SECRET-0003"
)

// hookServer runs the API with the official modules, a fake model and a
// fake Graph API, and a WhatsApp connection in an admin's workspace.
func hookServer(t *testing.T) *hookFixture {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	var logMu sync.Mutex
	log := slog.New(slog.NewTextHandler(lockedWriter{w: logs, mu: &logMu}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	vault, err := crypto.NewVault([]byte("0123456789abcdef0123456789abcdef"), st)
	if err != nil {
		t.Fatal(err)
	}
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	reg.Register(native.All()...)
	reg.RegisterCredential(native.Credentials()...)
	graph := &fakeGraph{}
	gs := httptest.NewServer(graph)
	t.Cleanup(gs.Close)
	base, _ := url.Parse(gs.URL)
	mods := &modules.Manager{Dir: t.TempDir(), Registry: reg, JS: script.New(2 * time.Second), Included: official.FS, Transport: toServer{base}}
	if err := mods.LoadAll(); err != nil {
		t.Fatal(err)
	}
	bus := eventbus.New()
	mgr := llm.NewManager(st, vault, llm.EnvConfig{})
	fake := &fakeLLM{}
	ud := userdata.New(t.TempDir())
	t.Cleanup(func() { ud.Close() })
	eng := engine.New(reg, script.New(2*time.Second), st, bus, vault, fake, engine.Options{Workers: 2, Timeout: time.Minute, UserData: ud}, log)
	eng.Start(ctx)
	sch := scheduler.New(st, eng, log)
	sch.Secrets = eng.CredentialData
	sch.IsHook = func(typ string) bool {
		n, ok := reg.Get(typ)
		_, hook := n.(nodes.HookTrigger)
		return ok && hook
	}
	mods.InUse = sch.HooksInUse
	s := New(Deps{Store: st, Engine: eng, Agent: agent.New(st, eng, mgr, bus, log), LLM: mgr, Scheduler: sch, Bus: bus, Vault: vault,
		Log: log, Infra: &infra.Manager{Store: st}, UserData: ud, Media: &media.Library{Dir: t.TempDir(), Records: st}, Modules: mods})
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	admin := &domain.User{Email: "admin@example.com", Name: "Admin", IsAdmin: true}
	if err := st.CreateUser(ctx, admin); err != nil {
		t.Fatal(err)
	}
	ws, err := st.CreateWorkspace(ctx, "Main", admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	token, hash, err := auth.NewToken("lf_")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAPIKey(ctx, admin.ID, "test", token[:10], hash, []string{"api", "mcp"}, false); err != nil {
		t.Fatal(err)
	}
	f := &hookFixture{st: st, api: s, server: srv.URL, ws: ws.ID, token: token, llm: fake, graph: graph, logs: logs}
	f.call(t, "POST", "/credentials", map[string]any{"type": "whatsapp.number", "name": "WhatsApp business number",
		"data": map[string]any{"token": waToken, "phoneId": "100000000000001", "verifyToken": waVerify, "appSecret": waApp}}, 201)
	return f
}

type lockedWriter struct {
	w  io.Writer
	mu *sync.Mutex
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (f *hookFixture) call(t *testing.T, method, path string, body any, want int) map[string]any {
	t.Helper()
	var rd io.Reader
	if s, ok := body.(string); ok {
		rd = strings.NewReader(s)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, f.server+"/api/v1/workspaces/"+f.ws+path, rd)
	req.Header.Set("Authorization", "Bearer "+f.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	raw, _ := io.ReadAll(res.Body)
	_ = json.Unmarshal(raw, &out)
	if want != 0 && res.StatusCode != want && !(want == 201 && res.StatusCode == 200) {
		t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, raw)
	}
	return out
}

// apply applies the example workflow (with the prefix changed when given),
// publishes and activates it, and returns its id.
func (f *hookFixture) apply(t *testing.T, prefix string) string {
	t.Helper()
	b, err := os.ReadFile("../../docs/examples/whatsapp-cloud-ai-reply.yaml")
	if err != nil {
		t.Fatal(err)
	}
	y := string(b)
	if prefix != "" {
		y = strings.ReplaceAll(y, `"!ia "`, `"`+prefix+`"`)
	}
	res := f.call(t, "POST", "/workflows/apply?publish=1", y, 201)
	if probs, _ := res["problems"].([]any); len(probs) > 0 {
		t.Fatalf("problems: %v", probs)
	}
	id := res["workflow"].(map[string]any)["id"].(string)
	f.call(t, "POST", "/workflows/"+id+"/activate", map[string]any{"active": true}, 200)
	if err := f.api.Scheduler.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	return id
}

// deliver posts a body to the workflow's address, signed with secret
// ("" sends no signature), and returns the status and the answer.
func (f *hookFixture) deliver(t *testing.T, wf string, body []byte, secret string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", f.server+"/hooks/m/"+wf, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// waitIdle waits until no execution of the workspace is queued or running.
func (f *hookFixture) waitIdle(t *testing.T) []store.ExecutionSummary {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		list, err := f.st.ListExecutions(context.Background(), store.ExecutionFilter{WorkspaceID: f.ws, Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		busy := false
		for _, e := range list {
			busy = busy || e.Status == string(domain.StatusQueued) || e.Status == string(domain.StatusRunning) || e.Status == "waiting"
		}
		if !busy {
			return list
		}
		if time.Now().After(deadline) {
			t.Fatalf("executions still running: %+v", list)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func metaDelivery(msgs []map[string]any, statuses []map[string]any) []byte {
	value := map[string]any{"messaging_product": "whatsapp",
		"metadata": map[string]any{"display_phone_number": "15550000000", "phone_number_id": "100000000000001"},
		"contacts": []any{map[string]any{"profile": map[string]any{"name": "Ana"}, "wa_id": "5511999990000"}}}
	if msgs != nil {
		value["messages"] = msgs
	}
	if statuses != nil {
		value["statuses"] = statuses
	}
	b, _ := json.Marshal(map[string]any{"object": "whatsapp_business_account",
		"entry": []any{map[string]any{"id": "200000000000002", "changes": []any{map[string]any{"field": "messages", "value": value}}}}})
	return b
}

func textMsg(id, text string) map[string]any {
	return map[string]any{"from": "5511999990000", "id": id, "timestamp": "1765972800", "type": "text", "text": map[string]any{"body": text}}
}

// The example flow end to end: a signed delivery with a question gets one
// model call and one reply to the same person, quoting the message; plain
// messages, statuses and the same delivery again start nothing.
func TestWhatsAppExampleFlow(t *testing.T) {
	f := hookServer(t)
	wf := f.apply(t, "")
	hook := f.server + "/hooks/m/" + wf

	// The subscription handshake.
	get := func(token string) (int, string) {
		res, err := http.Get(hook + "?hub.mode=subscribe&hub.verify_token=" + url.QueryEscape(token) + "&hub.challenge=1158201444")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if st, body := get(waVerify); st != 200 || body != "1158201444" {
		t.Fatalf("right verify token: %d %q", st, body)
	}
	if st, body := get("wrong"); st != 403 || strings.Contains(body, "1158201444") {
		t.Fatalf("wrong verify token: %d %q", st, body)
	}

	delivery := metaDelivery([]map[string]any{textMsg("wamid.Q1", "!ia Quanto é 7 vezes 8?"), textMsg("wamid.P1", "bom dia")},
		[]map[string]any{{"id": "wamid.OLD", "status": "delivered", "timestamp": "1765972801", "recipient_id": "5511999990000"}})
	if st, _ := f.deliver(t, wf, delivery, ""); st != 403 {
		t.Fatalf("unsigned: %d", st)
	}
	if st, _ := f.deliver(t, wf, delivery, "another-secret"); st != 403 {
		t.Fatalf("wrong signature: %d", st)
	}
	st, out := f.deliver(t, wf, delivery, waApp)
	if st != 200 || out["started"] != float64(2) || out["filtered"] != float64(1) {
		t.Fatalf("delivery: %d %v", st, out)
	}
	runs := f.waitIdle(t)
	if len(runs) != 2 {
		t.Fatalf("runs: %d", len(runs))
	}
	for _, r := range runs {
		if r.Status != string(domain.StatusSuccess) {
			ex, _ := f.st.Execution(context.Background(), f.ws, r.ID)
			t.Fatalf("run %s: %s %s", r.ID, r.Status, ex.Error)
		}
	}
	if f.llm.count() != 1 || f.graph.count() != 1 {
		t.Fatalf("model calls %d, sends %d", f.llm.count(), f.graph.count())
	}
	c := f.llm.calls[0]
	if c.Prompt != "Quanto é 7 vezes 8?" || c.ProviderID != "NVIDIA" || c.Model != "nvidia/nemotron-3.5-bolt-e4b" {
		t.Fatalf("model call: %+v", c)
	}
	sent := f.graph.sent[0]
	ctxMsg, _ := sent["context"].(map[string]any)
	text, _ := sent["text"].(map[string]any)
	if f.graph.paths[0] != "/v21.0/100000000000001/messages" || sent["to"] != "5511999990000" || ctxMsg["message_id"] != "wamid.Q1" ||
		text["body"] != "56" || f.graph.auth[0] != "Bearer "+waToken {
		t.Fatalf("reply: %s %v", f.graph.paths[0], sent)
	}

	// The service retries: nothing new.
	st, out = f.deliver(t, wf, delivery, waApp)
	if st != 200 || out["started"] != float64(0) || out["duplicates"] != float64(2) {
		t.Fatalf("again: %d %v", st, out)
	}
	// A status alone: filtered out (statuses are off by default).
	st, out = f.deliver(t, wf, metaDelivery(nil, []map[string]any{{"id": "wamid.OUT1", "status": "read", "timestamp": "1765972805", "recipient_id": "5511999990000"}}), waApp)
	if st != 200 || out["started"] != float64(0) {
		t.Fatalf("status: %d %v", st, out)
	}
	f.waitIdle(t)
	if f.llm.count() != 1 || f.graph.count() != 1 {
		t.Fatalf("after retries: model calls %d, sends %d", f.llm.count(), f.graph.count())
	}

	// What is kept: the executions hold the event, never the body or a
	// secret; the logs hold neither.
	for _, r := range runs {
		ex, err := f.st.Execution(context.Background(), f.ws, r.ID)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(ex)
		for _, bad := range []string{waToken, waVerify, waApp, "whatsapp_business_account", "X-Hub-Signature"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("execution %s holds %q", r.ID, bad)
			}
		}
		if ex.TriggerData["messageId"] == nil || ex.TriggerData["entry"] != nil {
			t.Errorf("trigger data: %v", ex.TriggerData)
		}
	}
	for _, bad := range []string{waToken, waVerify, waApp, "Quanto", "bom dia", "sha256="} {
		if strings.Contains(f.logs.String(), bad) {
			t.Errorf("logs hold %q", bad)
		}
	}

	// The module cannot go while a workflow listens with its trigger.
	if n := f.api.Scheduler.HooksInUse([]string{"whatsapp.messageReceived"}); n != 1 {
		t.Fatalf("in use: %d", n)
	}

	// Another prefix changes what is answered.
	if f.apply(t, "!teste ") != wf {
		t.Fatal("the workflow's address changed")
	}
	st, out = f.deliver(t, wf, metaDelivery([]map[string]any{textMsg("wamid.Q2", "!ia oi"), textMsg("wamid.Q3", "!teste Quanto é 7 vezes 8?")}, nil), waApp)
	if st != 200 || out["started"] != float64(2) {
		t.Fatalf("new prefix: %d %v", st, out)
	}
	f.waitIdle(t)
	if f.llm.count() != 2 || f.graph.count() != 2 || f.llm.calls[1].Prompt != "Quanto é 7 vezes 8?" ||
		f.graph.sent[1]["context"].(map[string]any)["message_id"] != "wamid.Q3" {
		t.Fatalf("after the prefix change: model calls %d, sends %d", f.llm.count(), f.graph.count())
	}

	// An address no workflow listens on, and a draft that is not active.
	if st, _ := f.deliver(t, "nope", delivery, waApp); st != 404 {
		t.Fatalf("unknown address: %d", st)
	}
	f.call(t, "POST", "/workflows/"+wf+"/activate", map[string]any{"active": false}, 200)
	_ = f.api.Scheduler.Reload(context.Background())
	if st, _ := f.deliver(t, wf, delivery, waApp); st != 404 {
		t.Fatalf("inactive workflow: %d", st)
	}
}

// Too large a body is refused before anything reads it.
func TestModuleHookLimits(t *testing.T) {
	f := hookServer(t)
	wf := f.apply(t, "")
	big := bytes.Repeat([]byte("a"), maxHookBody+10)
	if st, _ := f.deliver(t, wf, big, waApp); st != http.StatusRequestEntityTooLarge {
		t.Fatalf("large body: %d", st)
	}
	req, _ := http.NewRequest("PUT", f.server+"/hooks/m/"+wf, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("PUT: %d", res.StatusCode)
	}
}

// MCP explain and the assistant's catalogue show the module trigger.
func TestExplainModuleTrigger(t *testing.T) {
	f := hookServer(t)
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+f.token)
	out, err := f.api.mcpTool(r, "explain", map[string]any{"topic": "whatsapp.messageReceived"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Message received", "Starts the workflow", "/hooks/m/<workflow id>", "messageId", "phoneNumberId", "events"} {
		if !strings.Contains(out, want) {
			t.Errorf("explain lacks %q:\n%s", want, out)
		}
	}
	types, err := f.api.mcpTool(r, "explain", map[string]any{"topic": "types"})
	if err != nil || !strings.Contains(types, "whatsapp.messageReceived") || !strings.Contains(types, "whatsapp.reply") {
		t.Fatalf("types: %v\n%s", err, types)
	}
	found := false
	for _, d := range f.api.Engine.Registry().Search("whatsapp") {
		found = found || (d.Type == "whatsapp.messageReceived" && d.Kind == nodes.KindTrigger && d.Webhook == "module")
	}
	if !found {
		t.Fatal("search does not find the trigger")
	}
}
