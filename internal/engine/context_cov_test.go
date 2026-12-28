package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

type stubImages struct{ nodes.Images }
type stubInfra struct{ nodes.Infra }

// A step gets the image builder and the infrastructure only when the
// server has them, with an error that says why otherwise.
func TestStepImagesAndInfra(t *testing.T) {
	e := &Engine{}
	c := &nodeContext{ctx: context.Background(), eng: e, ex: &domain.Execution{WorkspaceID: "w1"}}
	if _, err := c.Images(); err == nil || !strings.Contains(err.Error(), "building images needs containers") {
		t.Fatalf("images without builder: %v", err)
	}
	if _, err := c.Infra(); err == nil || err.Error() != "infrastructure is unavailable on this server" {
		t.Fatalf("infra without manager: %v", err)
	}
	im, in := &stubImages{}, &stubInfra{}
	e.SetImages(im)
	e.SetInfra(in)
	if got, err := c.Images(); err != nil || got != im {
		t.Fatalf("images = %v, %v", got, err)
	}
	if got, err := c.Infra(); err != nil || got != in {
		t.Fatalf("infra = %v, %v", got, err)
	}
}

// volumeStore makes the volumes a step names, in the run's workspace.
type volumeStore struct {
	Store
	ws    string
	names []string
}

func (s *volumeStore) EnsureVolumes(_ context.Context, ws string, names []string) (map[string]string, error) {
	s.ws, s.names = ws, names
	out := map[string]string{}
	for _, n := range names {
		out[n] = "/volumes/" + ws + "/" + n
	}
	return out, nil
}

func TestStepVolumesAreTheWorkspaces(t *testing.T) {
	st := &volumeStore{}
	c := &nodeContext{ctx: context.Background(), eng: &Engine{store: st}, ex: &domain.Execution{WorkspaceID: "w1"}}
	got, err := c.Volumes([]string{"data"})
	if err != nil || got["data"] != "/volumes/w1/data" || st.ws != "w1" || len(st.names) != 1 {
		t.Fatalf("volumes = %v, %v (asked %s %v)", got, err, st.ws, st.names)
	}
}

// logins opens one container.
type logins struct {
	nodes.Infra
	typ string
}

func (l logins) Login(_ context.Context, ws, name string) (string, map[string]any, error) {
	if ws != "w1" || name != "shop-db" {
		return "", nil, domain.ErrNotFound
	}
	return l.typ, map[string]any{"host": name, "password": "made-up"}, nil
}

// A step names a container of its workspace in place of a connection.
func TestStepOpensAContainerByName(t *testing.T) {
	e := &Engine{}
	c := &nodeContext{ctx: context.Background(), eng: e, ex: &domain.Execution{WorkspaceID: "w1"},
		node: domain.Node{Credential: "container/shop-db"}, desc: nodes.Descriptor{Credentials: []string{"postgres"}}}
	if _, _, err := c.Credential(); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("no infrastructure: %v", err)
	}
	e.SetInfra(logins{typ: "postgres"})
	if typ, data, err := c.Credential(); err != nil || typ != "postgres" || data["host"] != "shop-db" {
		t.Fatalf("login = %s %v %v", typ, data, err)
	}
	c.node.Credential = "container/ghost"
	if _, _, err := c.Credential(); err == nil {
		t.Fatal("a container that is not there was opened")
	}
	c.node.Credential = "container/shop-db"
	e.SetInfra(logins{typ: "redis"})
	if _, _, err := c.Credential(); err == nil || !strings.Contains(err.Error(), "opened as redis, but this step accepts postgres") {
		t.Fatalf("another type: %v", err)
	}
}

// A program in a container gets copies of the items: one it gives back as it
// was is still that item, wherever it put it.
func TestWhatAProgramGaveBack(t *testing.T) {
	in := []domain.Item{{"n": 1}, {"n": 2}, {"n": 2}, {"n": 4}}
	c := &nodeContext{in: map[string][]domain.Item{"main": in}, trail: newTrail(map[string]lot{"main": {items: in}})}
	sources := func(v []any) [][]int {
		t.Helper()
		c.sameAs(v, in)
		items, err := nodes.ToItems(v)
		if err != nil {
			t.Fatal(err)
		}
		return c.trail.sources(nodes.Main(items))["main"]
	}
	item := func(n float64) map[string]any { return map[string]any{"json": map[string]any{"n": n}} }
	for name, tc := range map[string]struct {
		gave []any
		want string
	}{
		"in another order":     {[]any{item(4), item(1)}, "[[3] [0]]"},
		"as they came":         {[]any{item(1), item(2), item(2), item(4)}, "[[0] [1] [2] [3]]"},
		"two that are alike":   {[]any{map[string]any{"n": 2.0}}, "[[1 2]]"},
		"new ones, one each":   {[]any{item(10), item(20), item(20), item(40)}, "[[0] [1] [2] [3]]"},
		"new ones, sorted too": {[]any{item(4), item(20), item(20), item(1)}, "[[3] [] [] [0]]"},
		"not items at all":     {[]any{"a", nil}, "[[] []]"},
	} {
		if got := fmt.Sprint(sources(tc.gave)); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}
