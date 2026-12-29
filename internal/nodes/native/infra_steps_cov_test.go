package native

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/nodes"
)

// fakeInfra answers Get from a map and records the actions it is asked for.
type fakeInfra struct {
	objs   map[string]resource.Object
	getErr error
	actErr error
	result any
	acts   []string
	args   []map[string]any

	settled   []string
	settleErr error

	volumes map[string]string // their folders
}

func (f *fakeInfra) Get(_ context.Context, ws, kind, name string) (resource.Object, error) {
	if ws != "ws" {
		return resource.Object{}, errors.New("wrong workspace")
	}
	if f.getErr != nil {
		return resource.Object{}, f.getErr
	}
	o, ok := f.objs[kind+"/"+name]
	if !ok {
		return resource.Object{}, domain.ErrNotFound
	}
	return o, nil
}

func (f *fakeInfra) Act(_ context.Context, ws, wf, kind, name, action string, args map[string]any) (any, error) {
	f.acts = append(f.acts, ws+"|"+wf+"|"+kind+"/"+name+"|"+action)
	f.args = append(f.args, args)
	if f.actErr != nil {
		return nil, f.actErr
	}
	return f.result, nil
}

func (f *fakeInfra) Settle(_ context.Context, ws, name string) (resource.Object, error) {
	f.settled = append(f.settled, ws+"|"+name)
	return resource.Object{Kind: "container", Name: name, Status: &resource.Status{State: "ready", Summary: "2/2 ready"}}, f.settleErr
}

func (f *fakeInfra) VolumeRoot(_ context.Context, ws, name string) (*os.Root, error) {
	if name == "broken" {
		return nil, errors.New("disk failed")
	}
	dir, ok := f.volumes[name]
	if ws != "ws" || !ok {
		return nil, domain.ErrNotFound
	}
	return os.OpenRoot(dir)
}

func (f *fakeInfra) Login(context.Context, string, string) (string, map[string]any, error) {
	return "", nil, domain.ErrNotFound
}

// infraCtx is fakeCtx with the infrastructure, check mode and audit.
type infraCtx struct {
	*fakeCtx
	infra  nodes.Infra
	check  bool
	audits []string
}

func (c *infraCtx) Infra() (nodes.Infra, error) {
	if c.infra == nil {
		return nil, errors.New("infrastructure is unavailable on this server")
	}
	return c.infra, nil
}
func (c *infraCtx) Check() bool        { return c.check }
func (c *infraCtx) WorkflowID() string { return "wf1" }
func (c *infraCtx) Audit(action, target string, _ map[string]any) {
	c.audits = append(c.audits, action+" "+target)
}

func infraNode(t *testing.T, typ string) nodes.Node {
	t.Helper()
	for _, n := range infraSteps() {
		if n.Descriptor().Type == typ {
			return n
		}
	}
	t.Fatalf("no step %s", typ)
	return nil
}

func newInfraCtx(n nodes.Node, in nodes.Infra, params map[string]any, items ...domain.Item) *infraCtx {
	return &infraCtx{fakeCtx: &fakeCtx{desc: n.Descriptor(), params: params, in: items}, infra: in}
}

func TestDeclareStepWithoutInfraFails(t *testing.T) {
	n := infraNode(t, "infra.container")
	_, err := n.Execute(newInfraCtx(n, nil, nil))
	if err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("err = %v, want infrastructure unavailable", err)
	}
}

func TestDeclareStepRejectsBadYAML(t *testing.T) {
	n := infraNode(t, "infra.volume")
	for _, text := range []string{"", ": : not yaml [", "- name: a\n- name: b"} {
		_, err := n.Execute(newInfraCtx(n, &fakeInfra{}, map[string]any{"resource": text}))
		if err == nil || err.Error() != "write one volume in YAML (name: …)" {
			t.Fatalf("%q: err = %v", text, err)
		}
	}
}

func TestDeclareStepNotPublishedYet(t *testing.T) {
	n := infraNode(t, "infra.volume")
	_, err := n.Execute(newInfraCtx(n, &fakeInfra{}, map[string]any{"resource": "name: data"}))
	if err == nil || err.Error() != `volume "data" does not exist yet: publish the workflow to create it` {
		t.Fatalf("err = %v", err)
	}
}

func TestDeclareStepPassesOtherErrors(t *testing.T) {
	n := infraNode(t, "infra.volume")
	_, err := n.Execute(newInfraCtx(n, &fakeInfra{getErr: errors.New("store down")}, map[string]any{"resource": "name: data"}))
	if err == nil || err.Error() != "store down" {
		t.Fatalf("err = %v, want the store error", err)
	}
}

func TestDeclareStepOutputsState(t *testing.T) {
	n := infraNode(t, "infra.volume")
	in := &fakeInfra{objs: map[string]resource.Object{
		"volume/data": {Kind: "volume", Name: "data", Status: &resource.Status{State: "idle", Reason: "Unused", Message: "not mounted", Summary: "2048 MB"}},
		"volume/bare": {Kind: "volume", Name: "bare"},
	}}
	res, err := n.Execute(newInfraCtx(n, in, map[string]any{"resource": "name: data\nsizeMb: 2048"}))
	if err != nil {
		t.Fatal(err)
	}
	it := res["main"][0]
	if it["kind"] != "volume" || it["name"] != "data" || it["state"] != "idle" || it["reason"] != "Unused" ||
		it["message"] != "not mounted" || it["summary"] != "2048 MB" {
		t.Fatalf("item = %v", it)
	}
	// Without a status only the kind and name are given.
	res, err = n.Execute(newInfraCtx(n, in, map[string]any{"resource": "name: bare"}))
	if err != nil {
		t.Fatal(err)
	}
	if it := res["main"][0]; len(it) != 2 || it["name"] != "bare" {
		t.Fatalf("item = %v, want only kind and name", it)
	}
}

func TestInfraActionWithoutInfraFails(t *testing.T) {
	n := infraNode(t, "infra.action")
	_, err := n.Execute(newInfraCtx(n, nil, map[string]any{"name": "api", "action": "restart"}))
	if err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("err = %v", err)
	}
}

func TestInfraActionValidatesParams(t *testing.T) {
	n := infraNode(t, "infra.action")
	cases := []struct {
		params map[string]any
		want   string
	}{
		{map[string]any{"name": "  ", "action": "restart"}, "set the resource's name and the action"},
		{map[string]any{"name": "api", "action": ""}, "set the resource's name and the action"},
		{map[string]any{"name": "api", "action": "attach"}, "a running workflow does not attach or detach resources"},
		{map[string]any{"name": "api", "action": " detach "}, "a running workflow does not attach or detach resources"},
		{map[string]any{"name": "api", "action": "rollback", "args": []any{2}}, `arguments are an object, like {"revision": 2}`},
	}
	for _, tc := range cases {
		in := &fakeInfra{}
		_, err := n.Execute(newInfraCtx(n, in, tc.params))
		if err == nil || err.Error() != tc.want {
			t.Fatalf("%v: err = %v, want %q", tc.params, err, tc.want)
		}
		if len(in.acts) != 0 {
			t.Fatalf("%v: acted %v on invalid params", tc.params, in.acts)
		}
	}
}

// errParamCtx fails to read one parameter, like a broken expression.
type errParamCtx struct {
	*infraCtx
	bad string
}

func (c *errParamCtx) String(n string, i int) (string, error) {
	if n == c.bad {
		return "", errors.New("bad expression in " + n)
	}
	return c.infraCtx.String(n, i)
}

func TestInfraActionParamErrors(t *testing.T) {
	n := infraNode(t, "infra.action")
	for _, bad := range []string{"name", "action"} {
		c := &errParamCtx{infraCtx: newInfraCtx(n, &fakeInfra{}, map[string]any{"name": "api", "action": "restart"}), bad: bad}
		_, err := n.Execute(c)
		if err == nil || err.Error() != "bad expression in "+bad {
			t.Fatalf("%s: err = %v", bad, err)
		}
	}
}

func TestInfraActionCheckModeDoesNothing(t *testing.T) {
	n := infraNode(t, "infra.action")
	in := &fakeInfra{}
	c := newInfraCtx(n, in, map[string]any{"kind": "job", "name": "backup", "action": "run"})
	c.check = true
	res, err := n.Execute(c)
	if err != nil {
		t.Fatal(err)
	}
	it := res["main"][0]
	if it["kind"] != "job" || it["name"] != "backup" || it["action"] != "run" || it["changed"] != true {
		t.Fatalf("item = %v", it)
	}
	if len(in.acts) != 0 || len(c.audits) != 0 {
		t.Fatalf("check mode acted: %v %v", in.acts, c.audits)
	}
}

func TestInfraActionActsPerItemAndAudits(t *testing.T) {
	n := infraNode(t, "infra.action")
	in := &fakeInfra{result: map[string]any{"revision": 3, "ok": true}}
	c := newInfraCtx(n, in, map[string]any{"name": "{{ $json.app }}", "action": "rollback", "args": map[string]any{"revision": 3}},
		domain.Item{"app": "api"}, domain.Item{"app": "web"})
	res, err := n.Execute(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(res["main"]) != 2 {
		t.Fatalf("got %d items", len(res["main"]))
	}
	for i, name := range []string{"api", "web"} {
		it := res["main"][i]
		if it["kind"] != "container" || it["name"] != name || it["action"] != "rollback" || it["revision"] != 3 || it["ok"] != true {
			t.Fatalf("item %d = %v", i, it)
		}
		if in.acts[i] != "ws|wf1|container/"+name+"|rollback" || in.args[i]["revision"] != 3 {
			t.Fatalf("act %d = %s %v", i, in.acts[i], in.args[i])
		}
		if c.audits[i] != "infra.rollback container/"+name {
			t.Fatalf("audit %d = %s", i, c.audits[i])
		}
	}
}

// What makes new copies is over when they are ready: the step waits for
// that, also in workflows saved before it did, and fails when the new
// version is refused.
func TestInfraActionWaitsForTheOutcome(t *testing.T) {
	n := infraNode(t, "infra.action")
	for _, c := range []struct {
		params map[string]any
		waits  bool
	}{
		{map[string]any{"name": "api", "action": "restart"}, true},
		{map[string]any{"name": "api", "action": "start"}, true},
		{map[string]any{"name": "api", "action": "rollback"}, true},
		{map[string]any{"name": "api", "action": "restart", "wait": false}, false},
		{map[string]any{"name": "api", "action": "stop"}, false},
		{map[string]any{"kind": "job", "name": "api", "action": "run"}, false},
	} {
		in := &fakeInfra{result: map[string]any{"message": "restarting"}}
		res, err := n.Execute(newInfraCtx(n, in, c.params))
		if err != nil {
			t.Fatal(err)
		}
		it := res["main"][0]
		if waited := len(in.settled) == 1 && in.settled[0] == "ws|api"; waited != c.waits || (it["state"] == "ready" && it["summary"] == "2/2 ready") != c.waits {
			t.Errorf("%v: waited %v, passed on %v", c.params, in.settled, it)
		}
		in.settleErr = errors.New(`container "api": version 5 was refused`)
		if _, err := n.Execute(newInfraCtx(n, in, c.params)); (err != nil) != c.waits {
			t.Errorf("%v refused: %v", c.params, err)
		}
	}
}

func TestInfraActionNonObjectResult(t *testing.T) {
	n := infraNode(t, "infra.action")
	in := &fakeInfra{result: []any{"event one", "event two"}}
	res, err := n.Execute(newInfraCtx(n, in, map[string]any{"name": "api", "action": "events"}))
	if err != nil {
		t.Fatal(err)
	}
	it := res["main"][0]
	if r, ok := it["result"].([]any); !ok || len(r) != 2 || it["action"] != "events" {
		t.Fatalf("item = %v, want the answer under result", it)
	}
	if in.args[0] != nil {
		t.Fatalf("args = %v, want none", in.args[0])
	}
}

func TestInfraActionError(t *testing.T) {
	n := infraNode(t, "infra.action")
	in := &fakeInfra{actErr: errors.New("container \"api\" not found")}
	c := newInfraCtx(n, in, map[string]any{"name": "api", "action": "restart"})
	_, err := n.Execute(c)
	if err == nil || err.Error() != `container "api" not found` {
		t.Fatalf("err = %v", err)
	}
	if len(c.audits) != 0 {
		t.Fatalf("a failed action was audited: %v", c.audits)
	}
}

// What runs says how to reach it, and where its password is, not what it is.
func TestDeclareStepSaysHowToReachIt(t *testing.T) {
	in := &fakeInfra{objs: map[string]resource.Object{
		"container/db": {Kind: "container", Name: "db", Spec: map[string]any{"image": "postgres:17", "port": 5432,
			"login": map[string]any{"type": "postgres", "user": "postgres", "secret": "db", "key": "password"}}},
		"domain/shop.example.com": {Kind: "domain", Name: "shop.example.com"},
	}}
	run := func(kind, text string) domain.Item {
		n := infraNode(t, "infra."+kind)
		res, err := n.Execute(newInfraCtx(n, in, map[string]any{"resource": text}))
		if err != nil {
			t.Fatal(err)
		}
		return res["main"][0]
	}
	db := run("container", "name: db\ntemplate: postgres")
	secret, _ := db["secret"].(map[string]any)
	if db["host"] != "db" || db["port"] != 5432 || secret["name"] != "db" || secret["key"] != "password" {
		t.Errorf("container: %v", db)
	}
	if it := run("domain", "name: shop.example.com\nto: site"); it["url"] != "https://shop.example.com" {
		t.Errorf("domain: %v", it)
	}
}
