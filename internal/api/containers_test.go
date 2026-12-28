package api

import (
	"context"
	"fmt"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

// memEngine holds a workspace's containers in memory.
type memEngine struct {
	container.Engine
	ctrs map[string]*container.Info
}

func (e *memEngine) List(_ context.Context, labels map[string]string, _ bool) ([]container.Info, error) {
	var out []container.Info
	for _, c := range e.ctrs {
		if c.Labels[container.LabelWorkspace] == labels[container.LabelWorkspace] {
			out = append(out, *c)
		}
	}
	return out, nil
}

func (e *memEngine) Inspect(_ context.Context, ref string) (container.Info, error) {
	if c, ok := e.ctrs[ref]; ok {
		return *c, nil
	}
	return container.Info{}, domain.ErrNotFound
}

func (e *memEngine) Logs(context.Context, string, int) ([]container.LogLine, error) {
	return []container.LogLine{{Text: "hello from web"}}, nil
}

func (e *memEngine) Stop(_ context.Context, id string, _ time.Duration) error {
	e.ctrs[id].State = "exited"
	return nil
}

func (e *memEngine) Start(_ context.Context, id string) error {
	e.ctrs[id].State = "running"
	return nil
}

func (e *memEngine) Remove(_ context.Context, id string, _ bool) error {
	delete(e.ctrs, id)
	return nil
}

func (e *memEngine) Usage(context.Context, []string) ([]container.Usage, error) {
	return nil, container.ErrUsageUnavailable
}

// The containers of a workspace, over REST and MCP: listed, read, stopped,
// started and removed (audited); another workspace's are not found, and a
// stop of a stopped one is a conflict.
func TestContainersRESTAndMCP(t *testing.T) {
	s := restServer(t)
	lbl := func(ws string) map[string]string {
		return map[string]string{container.LabelManaged: "true", container.LabelWorkspace: ws}
	}
	s.api.Containers = &memEngine{ctrs: map[string]*container.Info{
		"web-1": {ID: "web-1", Name: "web-1", State: "running", Labels: lbl(s.ws)},
		"db-1":  {ID: "db-1", Name: "db-1", State: "running", Labels: lbl("other")},
	}}
	code, body := s.restDo(t, "GET", "/containers", s.viewer, "")
	restWant(t, code, body, 200, "web-1")
	if containsStr(body, "db-1") {
		t.Fatalf("another workspace's container is listed: %s", body)
	}
	code, body = s.restDo(t, "GET", "/containers/db-1/logs", s.viewer, "")
	restWant(t, code, body, 404)
	code, body = s.restDo(t, "GET", "/containers/web-1/logs?tail=5", s.viewer, "")
	restWant(t, code, body, 200, "hello from web")
	code, body = s.restDo(t, "POST", "/containers/web-1/stop", s.viewer, "")
	restWant(t, code, body, 403)

	mcp := s.restMCP(t, s.ctlFixture.admin.ID)
	out, err := mcp("list_containers", map[string]any{})
	restHas(t, out, err, "web-1")
	out, err = mcp("container_logs", map[string]any{"container": "web-1", "tail": 3})
	restHas(t, out, err, "hello from web")
	out, err = mcp("container_action", map[string]any{"container": "web-1", "action": "stop"})
	restHas(t, out, err, "exited")
	out, err = mcp("container_action", map[string]any{"container": "web-1", "action": "stop"})
	restFails(t, out, err, "not running")
	out, err = mcp("container_action", map[string]any{"container": "web-1", "action": "fly"})
	restFails(t, out, err, "stop, start or remove")
	code, body = s.restDo(t, "POST", "/containers/web-1/start", s.editor, "")
	restWant(t, code, body, 200, "running")
	out, err = mcp("container_action", map[string]any{"container": "web-1", "action": "remove"})
	restHas(t, out, err, "removed")
	if len(s.restAudit(t, "infra.container.")) < 3 {
		t.Fatalf("container changes are audited: %+v", s.restAudit(t, "infra.container."))
	}

	// The overview, events, quota and a workflow's plan.
	code, body = s.restDo(t, "GET", "/infra/summary", s.viewer, "")
	restWant(t, code, body, 200, `"kinds"`, `"failed":[]`)
	// One project's, or what is in none.
	code, body = s.restDo(t, "POST", "/projects", s.editor, `{"name":"Shop"}`)
	restWant(t, code, body, 201, `"Shop"`)
	for _, c := range []string{`{"kind":"config","name":"menu","project":"Shop","data":{"a":"1"}}`, `{"kind":"config","name":"loose","data":{"a":"1"}}`} {
		code, body = s.restDo(t, "POST", "/infra/config", s.editor, c)
		restWant(t, code, body, 200)
	}
	for project, total := range map[string]int{"": 2, "?project=Shop": 1, "?project=none": 1} {
		code, body = s.restDo(t, "GET", "/infra/summary"+project, s.viewer, "")
		restWant(t, code, body, 200, fmt.Sprintf(`"config":{"total":%d,`, total))
	}
	code, body = s.restDo(t, "GET", "/infra/summary?project=Nope", s.viewer, "")
	restWant(t, code, body, 400, "no project")
	out, err = mcp("infra_overview", map[string]any{})
	restHas(t, out, err, `"containers"`)
	out, err = mcp("infra_events", map[string]any{"kind": "container", "warnings": true, "limit": 5})
	restHas(t, out, err, `"events"`)
	out, err = mcp("get_quota", map[string]any{})
	restHas(t, out, err, "{")
	wf := infraWorkflow(t, s, "Planned")
	out, err = mcp("plan_workflow", map[string]any{"workflow": wf.Name})
	restHas(t, out, err, "cfg-")
	out, err = mcp("plan_workflow", map[string]any{"workflow": "nope"})
	restFails(t, out, err, "")
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// MCP reads and adds a table's rows: filtered, sorted and limited.
func TestMCPTableRows(t *testing.T) {
	s := restServer(t)
	code, body := s.restDo(t, "POST", "/tables", s.editor, `{"name":"leads","columns":[{"name":"name","type":"text"},{"name":"score","type":"number"}]}`)
	if code != 201 {
		t.Skipf("tables are not available here: %d %s", code, body)
	}
	mcp := s.restMCP(t, s.ctlFixture.admin.ID)
	out, err := mcp("add_rows", map[string]any{"table": "leads", "rows": []any{map[string]any{"name": "Ana", "score": 3}, map[string]any{"name": "Bia", "score": 9}}})
	restHas(t, out, err, `"added": 2`)
	out, err = mcp("query_table", map[string]any{"table": "leads", "sort": "-score", "limit": 1})
	restHas(t, out, err, "Bia")
	out, err = mcp("query_table", map[string]any{"table": "leads", "where": []any{map[string]any{"column": "name", "op": "eq", "value": "Ana"}}})
	restHas(t, out, err, "Ana")
	out, err = mcp("query_table", map[string]any{"table": "nope"})
	restFails(t, out, err, "")
	out, err = mcp("add_rows", map[string]any{"table": "nope", "rows": []any{}})
	restFails(t, out, err, "")
}

// Without a container engine nor infrastructure, the routes answer empty
// or not found.
func TestContainersWithoutEngine(t *testing.T) {
	s := restServer(t)
	s.api.Containers = nil
	code, body := s.restDo(t, "GET", "/containers", s.viewer, "")
	restWant(t, code, body, 200, "[]")
	code, body = s.restDo(t, "GET", "/containers/x/logs", s.viewer, "")
	restWant(t, code, body, 404)
	code, body = s.restDo(t, "POST", "/containers/x/stop", s.editor, "")
	restWant(t, code, body, 404)
	s.api.Infra = nil
	code, body = s.restDo(t, "GET", "/infra/summary", s.viewer, "")
	restWant(t, code, body, 200, `"failed":[]`)
}

// MCP's container list carries each one's CPU and memory when measured.
func TestMCPContainersWithUsage(t *testing.T) {
	s := restServer(t)
	eng := &usageEngine{memEngine: memEngine{ctrs: map[string]*container.Info{
		"web-1": {ID: "web-1", Name: "web-1", State: "running", Labels: map[string]string{container.LabelManaged: "true", container.LabelWorkspace: s.ws}},
	}}}
	s.api.Containers = eng
	s.api.Infra.Engine = eng
	mcp := s.restMCP(t, s.ctlFixture.admin.ID)
	out, err := mcp("list_containers", map[string]any{})
	restHas(t, out, err, `"cpuPercent": 42`)
	out, err = mcp("container_logs", map[string]any{"container": "nope"})
	restFails(t, out, err, "")
}

type usageEngine struct{ memEngine }

func (e *usageEngine) Usage(context.Context, []string) ([]container.Usage, error) {
	return []container.Usage{{ID: "web-1", CPUPercent: 42, MemoryBytes: 1 << 20}}, nil
}

func (e *usageEngine) Images(context.Context) ([]container.ImageInfo, error) { return nil, nil }
