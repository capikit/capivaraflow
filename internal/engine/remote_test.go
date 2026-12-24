package engine_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/netguard"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
	"capivaraflow/internal/script"
)

// counted wraps a step type and counts the times it runs.
type counted struct {
	nodes.Node
	n *atomic.Int64
}

func (c counted) Execute(ctx nodes.Context) (nodes.Result, error) {
	c.n.Add(1)
	return c.Node.Execute(ctx)
}

// workerLink connects a worker "process" (in this test, a goroutine with a
// registry of its own that counts what it runs) to the engine.
func workerLink(t *testing.T, eng *engine.Engine) (ws *engine.Workers, ran *atomic.Int64, drop func()) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "w.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	ws = engine.NewWorkers(quiet)
	eng.SetWorkers(ws)
	go ws.Serve(l)
	ran = &atomic.Int64{}
	reg := nodes.NewRegistry()
	for _, n := range append(core.All(), native.All()...) {
		reg.Register(counted{n, ran})
	}
	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go engine.RunWorker(ctx, conn, reg, script.New(time.Second), quiet)
	for i := 0; !ws.Connected(); i++ {
		if i > 300 {
			t.Fatal("the worker did not connect")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return ws, ran, func() {
		conn.Close()
		for i := 0; ws.Connected() && i < 300; i++ {
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func ordersGraph(t *testing.T) domain.Graph {
	return graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "c", Type: "core.code", Name: "Orders", Params: map[string]any{
			"code": "console.log('three orders'); return [{json:{id:1,total:100}},{json:{id:2,total:900}},{json:{id:3,total:600}}]"}},
		{Op: "add_node", ID: "if", Type: "core.if", Name: "Big?", Params: map[string]any{"condition": "{{ $json.total > 500 }}"}},
		{Op: "add_node", ID: "vip", Type: "core.set", Name: "VIP", Params: map[string]any{
			"fields": []any{map[string]any{"name": "label", "value": "VIP #{{ $json.id }} of {{ $('Orders').items.length }}"}}}},
		{Op: "connect", Source: "t", Target: "c"},
		{Op: "connect", Source: "c", Target: "if"},
		{Op: "connect", Source: "if", SourcePort: "true", Target: "vip"},
	})
}

// Steps that only compute run in the worker process, with the same result
// as in the server: outputs, logs, and expressions that read other steps.
// The trigger stays in the server, and so does everything when no worker
// is connected or the step is too large to copy.
func TestPortableStepsRunInTheWorkerProcess(t *testing.T) {
	eng, _ := setup(t)
	check := func(res domain.Execution) {
		t.Helper()
		if res.Status != domain.StatusSuccess {
			t.Fatalf("status %s: %s", res.Status, res.Error)
		}
		vip := runsOf(res, "vip")
		if len(vip) != 1 || len(vip[0].Output["main"]) != 2 {
			t.Fatalf("the last step's runs: %+v", vip)
		}
		code := runsOf(res, "c")[0]
		if len(code.Logs) != 1 || code.Logs[0].Message != "three orders" {
			t.Fatalf("the code step's log: %+v", code.Logs)
		}
	}
	local := run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: ordersGraph(t)})
	check(local)

	_, ran, drop := workerLink(t, eng)
	remote := run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: ordersGraph(t)})
	check(remote)
	if ran.Load() != 3 {
		t.Fatalf("steps the worker ran: %d, want 3 (code, if, set)", ran.Load())
	}
	want, got := runsOf(local, "vip")[0].Output["main"], runsOf(remote, "vip")[0].Output["main"]
	if got[0]["label"] != want[0]["label"] || got[1]["label"] != "VIP #3 of 3" {
		t.Fatalf("in the worker %v, in the server %v", got, want)
	}

	restore := engine.SetMaxStepFrame(10)
	check(run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: ordersGraph(t)}))
	restore()
	if ran.Load() != 3 {
		t.Fatalf("a step too large to copy went to the worker (%d runs)", ran.Load())
	}
	drop()
	defer engine.SetWorkerStartWait(50 * time.Millisecond)()
	check(run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: ordersGraph(t)}))
	if ran.Load() != 3 {
		t.Fatalf("a worker that left still ran steps (%d runs)", ran.Load())
	}
}

// Numbers are written the same in the worker process and in the server.
func TestNumbersInTheWorkerProcess(t *testing.T) {
	eng, _ := setup(t)
	texts := func() any {
		res := run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: graph(t, []domain.PatchOp{
			{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
			{Op: "add_node", ID: "c", Type: "core.code", Name: "Order", Params: map[string]any{"code": "return {total: 1500000, price: 1234567.5, big: 1e21, small: 0.25}"}},
			{Op: "add_node", ID: "s", Type: "core.set", Name: "Text", Params: map[string]any{
				"fields": []any{map[string]any{"name": "text", "value": "{{ $json.total }} {{ $json.price }} {{ $json.big }} {{ $json.small }} {{ $('Order').first().json.total }}"}}}},
			{Op: "connect", Source: "t", Target: "c"}, {Op: "connect", Source: "c", Target: "s"},
		})})
		if res.Status != domain.StatusSuccess {
			t.Fatal(res.Error)
		}
		return runsOf(res, "s")[0].Output["main"][0]["text"]
	}
	want := "1500000 1234567.5 1e+21 0.25 1500000"
	if got := texts(); got != want {
		t.Errorf("in the server: %v", got)
	}
	workerLink(t, eng)
	if got := texts(); got != want {
		t.Errorf("in the worker: %v", got)
	}
}

// A step's error in the worker is the step's error; so is a type the
// worker does not know.
func TestWorkerStepErrors(t *testing.T) {
	eng, _ := setup(t)
	workerLink(t, eng)
	res := run(t, eng, &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "c", Type: "core.code", Name: "Broken", Params: map[string]any{"code": "throw new Error('no stock')"}},
		{Op: "connect", Source: "t", Target: "c"},
	})})
	if res.Status != domain.StatusError || !strings.Contains(res.Error, "no stock") {
		t.Fatalf("%s: %s", res.Status, res.Error)
	}
}

// An HTTP step in the worker gets its connection from the server; stopping
// the run stops the step there, and a worker that goes away ends the step
// with the reason.
func TestWorkerHTTPStepCredentialStopAndGone(t *testing.T) {
	t.Cleanup(netguard.Swap(netguard.Config{Allow: []string{"127.0.0.0/8"}}))
	eng, st := setup(t)
	engine.RegisterForTest(eng, native.All()...)
	_, ran, drop := workerLink(t, eng)
	var auth atomic.Value
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.Store(r.Header.Get("Authorization"))
		if r.URL.Path == "/hang" {
			select {
			case <-hang:
			case <-r.Context().Done():
			}
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(func() { close(hang); srv.Close() })

	ctx := context.Background()
	sealed, err := engine.VaultForTest(eng).EncryptJSON(ctx, "ws", map[string]any{"token": "tok-123"})
	if err != nil {
		t.Fatal(err)
	}
	cred := &domain.Credential{WorkspaceID: "ws", Name: "API", Type: "httpBearer", Data: sealed}
	if err := st.CreateCredential(ctx, cred); err != nil {
		t.Fatal(err)
	}
	call := func(path string) *domain.Execution {
		return &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: graph(t, []domain.PatchOp{
			{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
			{Op: "add_node", ID: "h", Type: "http.request", Name: "Call", Credential: &cred.ID, Params: map[string]any{"url": srv.URL + path}},
			{Op: "connect", Source: "t", Target: "h"},
		})}
	}
	res := run(t, eng, call("/"))
	if res.Status != domain.StatusSuccess || ran.Load() != 1 || auth.Load() != "Bearer tok-123" {
		t.Fatalf("%s %s; worker runs %d; authorization %q", res.Status, res.Error, ran.Load(), auth.Load())
	}

	wait := func(ex *domain.Execution) domain.Execution {
		t.Helper()
		c, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		res, err := eng.Wait(c, "", ex.ID)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	started := func(n int64) {
		t.Helper()
		for i := 0; ran.Load() < n; i++ {
			if i > 400 {
				t.Fatal("the step did not start in the worker")
			}
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
	}
	stopped := call("/hang")
	if err := eng.Submit(ctx, stopped); err != nil {
		t.Fatal(err)
	}
	started(2)
	eng.Cancel(stopped.ID)
	if res := wait(stopped); res.Status != domain.StatusCanceled {
		t.Fatalf("a stopped run: %s %s", res.Status, res.Error)
	}

	gone := call("/hang")
	if err := eng.Submit(ctx, gone); err != nil {
		t.Fatal(err)
	}
	started(3)
	drop()
	if res := wait(gone); res.Status != domain.StatusError || !strings.Contains(res.Error, "worker process stopped") {
		t.Fatalf("a run whose worker left: %s %s", res.Status, res.Error)
	}
}

// A step whose worker process went away under it is not tried again in the
// server (it may be what took the worker down): its retries wait for the
// worker, and fail when it does not come back.
func TestStepThatLostItsWorkerIsNotRetriedInTheServer(t *testing.T) {
	t.Cleanup(netguard.Swap(netguard.Config{Allow: []string{"127.0.0.0/8"}}))
	t.Cleanup(engine.SetWorkerBackWaitForTest(300 * time.Millisecond))
	eng, _ := setup(t)
	inServer := &atomic.Int64{}
	for _, n := range native.All() {
		engine.RegisterForTest(eng, counted{n, inServer})
	}
	_, ran, drop := workerLink(t, eng)
	var calls atomic.Int64
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		select {
		case <-hang:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(hang); srv.Close() })
	retry := 2
	ex := &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: graph(t, []domain.PatchOp{
		{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
		{Op: "add_node", ID: "h", Type: "http.request", Name: "Call", RetryOnFail: &retry, Params: map[string]any{"url": srv.URL + "/hang"}},
		{Op: "connect", Source: "t", Target: "h"},
	})}
	ctx := context.Background()
	if err := eng.Submit(ctx, ex); err != nil {
		t.Fatal(err)
	}
	for i := 0; ran.Load() < 1; i++ {
		if i > 400 {
			t.Fatal("the step did not start in the worker")
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	drop()
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := eng.Wait(c, "", ex.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != domain.StatusError || !strings.Contains(res.Error, "worker process stopped") {
		t.Fatalf("%s: %s", res.Status, res.Error)
	}
	if inServer.Load() != 0 || calls.Load() != 1 {
		t.Fatalf("after its worker left the step ran %d times in the server (%d calls went out)", inServer.Load(), calls.Load())
	}
}

// A result that cannot cross the link fails its own step and nothing else:
// the worker stays connected and runs the next one.
func TestWorkerResultThatCannotBeSent(t *testing.T) {
	eng, _ := setup(t)
	ws, _, _ := workerLink(t, eng)
	code := func(js string) *domain.Execution {
		return &domain.Execution{WorkspaceID: "ws", WorkflowID: "wf", Mode: domain.ModeManual, Graph: graph(t, []domain.PatchOp{
			{Op: "add_node", ID: "t", Type: "trigger.manual", Name: "Start"},
			{Op: "add_node", ID: "c", Type: "core.code", Name: "Code", Params: map[string]any{"code": js}},
			{Op: "connect", Source: "t", Target: "c"},
		})}
	}
	res := run(t, eng, code("return [{json:{x: 0/0}}]"))
	if res.Status == domain.StatusError && !strings.Contains(res.Error, "cannot be passed on") {
		t.Fatalf("a result with NaN: %s", res.Error)
	}
	if !ws.Connected() {
		t.Fatal("the worker was dropped")
	}
	if res := run(t, eng, code("return [{json:{ok:true}}]")); res.Status != domain.StatusSuccess {
		t.Fatalf("the step after it: %s %s", res.Status, res.Error)
	}
}

// Which steps may leave the server.
func TestPortable(t *testing.T) {
	for _, c := range []struct {
		node domain.Node
		want bool
	}{
		{domain.Node{Type: "core.set"}, true},
		{domain.Node{Type: "core.code"}, true},
		{domain.Node{Type: "core.code", Params: map[string]any{"language": "python"}}, false},
		{domain.Node{Type: "core.loop"}, false},
		{domain.Node{Type: "table.insert"}, false},
		{domain.Node{Type: "http.request", Params: map[string]any{"url": "https://api.example.com/x"}}, true},
		{domain.Node{Type: "http.request", Params: map[string]any{"url": "https://api.example.com/x/{{ $json.id }}"}}, true},
		{domain.Node{Type: "http.request", Params: map[string]any{"url": "http://shop:8080/health"}}, false},
		{domain.Node{Type: "http.request", Params: map[string]any{"url": "{{ $json.url }}"}}, false},
		{domain.Node{Type: "http.request", Params: map[string]any{"url": "https://{{ $json.host }}/x"}}, false},
		{domain.Node{Type: "http.request", Params: map[string]any{"url": "https://api.example.com{{ $json.path }}"}}, false},
		{domain.Node{Type: "http.request"}, false},
	} {
		if got := engine.Portable(c.node); got != c.want {
			t.Errorf("%s %v: %v, want %v", c.node.Type, c.node.Params, got, c.want)
		}
	}
}
