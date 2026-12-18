package native

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

func items(n int) []domain.Item {
	out := make([]domain.Item, n)
	for i := range out {
		out[i] = domain.Item{"n": i}
	}
	return out
}

// failOn makes one item fail and the others give a result.
func failOn(bad int) func(i int, it domain.Item) ([]domain.Item, error) {
	return func(i int, it domain.Item) ([]domain.Item, error) {
		if i == bad {
			return nil, errors.New("refused")
		}
		return []domain.Item{{"n": it["n"], "ok": true}}, nil
	}
}

func TestPerItemFailureFailsTheStep(t *testing.T) {
	c := &fakeCtx{in: items(4)}
	_, err := perItem(c, 2, failOn(2))
	if err == nil || err.Error() != "item 2: refused" {
		t.Fatalf("err = %v, want the step to fail on item 2", err)
	}
}

func TestPerItemContinueOnErrorKeepsTheOtherItems(t *testing.T) {
	c := &fakeCtx{in: items(8), node: domain.Node{ContinueOnFail: true}}
	out, err := perItem(c, 3, failOn(5))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 8 {
		t.Fatalf("got %d items, want 8", len(out))
	}
	for i, it := range out {
		if it["n"] != i {
			t.Fatalf("item %d is %v: order not kept", i, it)
		}
		if i == 5 {
			if it["error"] != "refused" || it["ok"] != nil {
				t.Fatalf("failed item = %v, want its input with the error", it)
			}
			continue
		}
		if it["ok"] != true || it["error"] != nil {
			t.Fatalf("item %d = %v, want its own result", i, it)
		}
	}
}

func TestPerItemContinueOnErrorRetriesOnlyTheFailingItem(t *testing.T) {
	var calls [3]atomic.Int32
	c := &fakeCtx{in: items(3), node: domain.Node{ContinueOnFail: true, RetryOnFail: 1}}
	out, err := perItem(c, 3, func(i int, it domain.Item) ([]domain.Item, error) {
		if calls[i].Add(1) == 1 && i == 1 {
			return nil, errors.New("busy")
		}
		return []domain.Item{{"n": it["n"], "ok": true}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, it := range out {
		if it["ok"] != true {
			t.Fatalf("item %d = %v, want the retry to have worked", i, it)
		}
	}
	if calls[0].Load() != 1 || calls[1].Load() != 2 || calls[2].Load() != 1 {
		t.Fatalf("calls = %d %d %d, want only item 1 retried", calls[0].Load(), calls[1].Load(), calls[2].Load())
	}
}

func TestPerItemContinueOnErrorCatchesPanics(t *testing.T) {
	c := &fakeCtx{in: items(2), node: domain.Node{ContinueOnFail: true}}
	out, err := perItem(c, 2, func(i int, it domain.Item) ([]domain.Item, error) {
		if i == 0 {
			panic("boom")
		}
		return []domain.Item{it}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if msg, _ := out[0]["error"].(string); !strings.Contains(msg, "boom") || out[1]["error"] != nil {
		t.Fatalf("out = %v", out)
	}
}

func TestPerItemStoppedRunStopsTheStep(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c := &fakeCtx{in: items(2), ctx: ctx, node: domain.Node{ContinueOnFail: true}}
	_, err := perItem(c, 1, func(i int, it domain.Item) ([]domain.Item, error) {
		cancel()
		return nil, fmt.Errorf("stopped: %w", ctx.Err())
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the run's cancellation", err)
	}
}

// countingServices answers Get with a stopped service and counts the calls.
type countingServices struct {
	nodes.Services
	gets atomic.Int32
}

func (f *countingServices) Get(_ context.Context, ws, name string) (domain.Service, error) {
	f.gets.Add(1)
	return domain.Service{WorkspaceID: ws, Name: name, Image: "img"}, nil
}
func (f *countingServices) Status(domain.Service) domain.ServiceStatus { return domain.ServiceStatus{} }

type servicesCtx struct {
	*fakeCtx
	svcs *countingServices
}

func (c servicesCtx) Services() (nodes.Services, error) { return c.svcs, nil }
func (c servicesCtx) WorkflowID() string                { return "wf" }
func (c servicesCtx) Check() bool                       { return false }

func TestServiceRunsPerItemOrOnce(t *testing.T) {
	n := serviceNode()
	for _, tc := range []struct {
		once bool
		want int
	}{{false, 3}, {true, 1}} {
		svcs := &countingServices{}
		c := servicesCtx{fakeCtx: &fakeCtx{desc: n.Descriptor(), in: items(3),
			params: map[string]any{"operation": "get", "name": "web", "once": tc.once}}, svcs: svcs}
		res, err := n.Execute(c)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(res["main"]); got != tc.want || int(svcs.gets.Load()) != tc.want {
			t.Fatalf("once=%v: %d items, %d calls, want %d", tc.once, got, svcs.gets.Load(), tc.want)
		}
	}
}
