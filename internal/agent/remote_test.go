package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/netguard"
)

// elsewhere is a provider that must not be called in the server's process:
// its spec is what the assistant process builds and calls.
type elsewhere struct {
	scripted
	spec  llm.Spec
	local atomic.Int32
}

func (e *elsewhere) Get(context.Context, string, string) (llm.Provider, llm.Info, error) {
	return e, llm.Info{ID: "fake", Kind: "openai_compat", Name: "Fake"}, nil
}

func (e *elsewhere) Spec(context.Context, string, string) (llm.Spec, error) { return e.spec, nil }

func (e *elsewhere) Stream(context.Context, llm.Request, func(llm.Event)) (*llm.Response, error) {
	e.local.Add(1)
	return nil, errors.New("the model was called in the server's process")
}

// modelServer speaks the OpenAI streaming protocol: a tool call first, then
// a closing text. hold, when set, makes every later answer wait for it.
func modelServer(t *testing.T, hold chan struct{}) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	t.Cleanup(netguard.Swap(netguard.Config{Allow: []string{"127.0.0.0/8"}}))
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		switch n := calls.Add(1); {
		case hold != nil:
			w.(http.Flusher).Flush()
			select {
			case <-hold:
			case <-r.Context().Done():
			}
		case n == 1:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"get_node_type","arguments":"{\"type\":\"core.set\"}"}}]}}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`+"\n\n")
		default:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"all done"}}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`+"\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

// link starts the server's end on a socket and an assistant process's end
// (here a goroutine) connected to it.
func link(t *testing.T, f *fixture, ag *agent.Agent) (drop func()) {
	t.Helper()
	l, err := net.Listen("unix", filepath.Join(t.TempDir(), "a.sock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	as := agent.NewAssistants(f.log)
	go as.Serve(l)
	ag.SetAssistants(as)
	c, err := net.Dial("unix", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go agent.RunAssistant(ctx, c, f.log)
	for i := 0; !as.Connected(); i++ {
		if i > 200 {
			t.Fatal("the assistant process did not connect")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return func() { c.Close() }
}

// With an assistant process connected, the model is called there; the
// server runs the tools and keeps the conversation.
func TestTurnRunsInTheAssistantProcess(t *testing.T) {
	f := setup(t)
	srv, calls := modelServer(t, nil)
	model := &elsewhere{spec: llm.Spec{Kind: "openai_compat", BaseURL: srv.URL, APIKey: "k", Model: "m"}}
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	link(t, f, ag)

	if _, err := ag.Send(*f.u, *f.wf, f.conv, "what does the set step take?", agent.Options{Mode: domain.AgentPlan}); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)
	if got := ag.LastError(f.conv.ID); got != "" {
		t.Fatalf("the turn failed: %s", got)
	}
	if model.local.Load() != 0 || calls.Load() != 2 {
		t.Fatalf("model calls: %d in the server, %d from the assistant process; want 0 and 2", model.local.Load(), calls.Load())
	}
	msgs, err := f.st.Messages(context.Background(), f.conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 4 {
		t.Fatalf("%d messages, want the question, the tool call, its result and the answer", len(msgs))
	}
	if result := string(msgs[2].Parts); !strings.Contains(result, "tool_result") || strings.Contains(result, `"is_error":true`) || !strings.Contains(result, "fields") {
		t.Fatalf("the tool's result: %s", result)
	}
	if !strings.Contains(string(msgs[3].Parts), "all done") || msgs[3].Provider != "openai_compat" {
		t.Fatalf("the answer: %s (%s)", msgs[3].Parts, msgs[3].Provider)
	}
}

// The look at the end of a turn crosses the link too: the process gets the
// facts from the server, and the person sees one message.
func TestALookCrossesTheLink(t *testing.T) {
	f := setup(t)
	t.Cleanup(netguard.Swap(netguard.Config{Allow: []string{"127.0.0.0/8"}}))
	ops, _ := json.Marshal(map[string]any{"summary": "s", "operations": weekly})
	call, _ := json.Marshal(string(ops))
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked = append(asked, string(b))
		w.Header().Set("Content-Type", "text/event-stream")
		switch len(asked) {
		case 1:
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"apply_patch","arguments":%s}}]}}]}`+"\n\n", call)
			fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`+"\n\n")
		default:
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":%q}}]}`+"\n\n", []string{"Built.", "OK"}[min(len(asked)-2, 1)])
			fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`+"\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	model := &elsewhere{spec: llm.Spec{Kind: "openai_compat", BaseURL: srv.URL, APIKey: "k", Model: "m"}}
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	link(t, f, ag)
	converseWith(t, f, ag, &model.scripted, "Every Monday at 8")
	if len(asked) != 3 || !strings.Contains(asked[2], "it starts every 60 minutes") || !strings.Contains(asked[2], "nothing was tested in this turn") {
		t.Fatalf("asked %d times, the last: %s", len(asked), asked[len(asked)-1])
	}
	if seen, _ := kept(t, f); len(seen) != 2 || seen[1] != "assistant: Built." {
		t.Errorf("the person sees %q", seen)
	}
}

// A turn is stopped across the link, and a process that goes away ends the
// turn with a reason; with none connected the turn runs in the server.
func TestAssistantProcessStopsAndGoesAway(t *testing.T) {
	f := setup(t)
	hold := make(chan struct{})
	defer close(hold)
	srv, calls := modelServer(t, hold)
	model := &elsewhere{spec: llm.Spec{Kind: "openai_compat", BaseURL: srv.URL, APIKey: "k", Model: "m"}}
	events, unsub := f.bus.Subscribe(eventbus.WorkflowTopic(f.wf.ID))
	defer unsub()
	ag := agent.New(f.st, f.eng, model, f.bus, f.log)
	drop := link(t, f, ag)
	opts := agent.Options{Mode: domain.AgentPlan}
	waitCall := func(n int32) {
		t.Helper()
		for i := 0; calls.Load() < n; i++ {
			if i > 500 {
				t.Fatalf("the model was not called (%d of %d)", calls.Load(), n)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	if _, err := ag.Send(*f.u, *f.wf, f.conv, "first", opts); err != nil {
		t.Fatal(err)
	}
	waitCall(1)
	ag.Stop(f.conv.ID)
	waitFinished(t, events)
	if turns := ag.Turns(f.conv.ID, 1); len(turns) != 1 || turns[0].Status != domain.TurnStopped {
		t.Fatalf("after a stop: %+v", turns)
	}

	if _, err := ag.Send(*f.u, *f.wf, f.conv, "second", opts); err != nil {
		t.Fatal(err)
	}
	waitCall(2)
	drop()
	waitFinished(t, events)
	if got := ag.LastError(f.conv.ID); !strings.Contains(got, "assistant process stopped") {
		t.Fatalf("after the process went away: %q", got)
	}

	// Nobody connected: the server runs the turn itself.
	for i := 0; ag.Busy(f.conv.ID); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := ag.Send(*f.u, *f.wf, f.conv, "third", opts); err != nil {
		t.Fatal(err)
	}
	waitFinished(t, events)
	if model.local.Load() == 0 {
		t.Fatal("with no assistant process the server did not run the turn")
	}
}
