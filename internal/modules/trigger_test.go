package modules

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

const hookYAML = `module: pinger
version: 1.0.0
name: Pinger
credentials:
  - name: app
    displayName: Pinger app
    fields:
      - {name: secret, label: Secret, type: string, secret: true}
      - {name: verify, label: Verify, type: string, secret: true}
triggers:
  - type: ping
    displayName: Ping received
    description: Starts on a ping.
    credential: app
    params:
      - {name: kinds, label: Kinds, type: string, noExpr: true, default: "a"}
    verify:
      query: {mode: hub.mode, token: hub.verify_token, challenge: hub.challenge}
      expectMode: subscribe
      tokenFrom: verify
    signature: {scheme: SCHEME, header: X-Sig, prefix: PREFIX, keyFrom: secret, encoding: ENC}
    events: events.js
    filters:
      - {param: kinds, field: kind}
    idField: id
    output:
      - {name: id, sample: p1}
      - {name: kind, sample: a}
`

const hookJS = `function execute(input) {
  if (input.body.boom) throw new Error("bad body");
  if (input.body.loop) { while (true) {} }
  return input.body.events;
}`

func hookTrigger(t *testing.T, scheme, prefix, enc string) *hook {
	t.Helper()
	y := strings.NewReplacer("SCHEME", scheme, "PREFIX", "'"+prefix+"'", "ENC", enc).Replace(hookYAML)
	man, err := Parse([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	return &hook{trigger{m: man, spec: man.Triggers[0], code: hookJS}}
}

var hookCred = map[string]any{"secret": "s3cret", "verify": "v-token"}

func TestTriggerSignatures(t *testing.T) {
	body := []byte(`{"events":[{"id":"1","kind":"a"}]}`)
	ctx := context.Background()
	for _, c := range []struct{ scheme, prefix, enc string }{
		{"hmac-sha256", "sha256=", "hex"}, {"hmac-sha256", "", "base64"}, {"hmac-sha1", "sha1=", "hex"}, {"token", "", "hex"},
	} {
		tr := hookTrigger(t, c.scheme, c.prefix, c.enc)
		good := sign(tr.spec.Signature, "s3cret", body)
		if res, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Header: good, Body: body}, nil, hookCred); err != nil || len(res.Events) != 1 {
			t.Errorf("%s valid: %v %v", c.scheme, res, err)
		}
		bad := sign(tr.spec.Signature, "other", body)
		if _, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Header: bad, Body: body}, nil, hookCred); !errors.Is(err, nodes.ErrHookForbidden) {
			t.Errorf("%s invalid: %v", c.scheme, err)
		}
		if _, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Header: http.Header{}, Body: body}, nil, hookCred); !errors.Is(err, nodes.ErrHookForbidden) {
			t.Errorf("%s missing: %v", c.scheme, err)
		}
		// A changed body with the old signature.
		if c.scheme != "token" {
			if _, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Header: good, Body: []byte(`{"events":[]}`)}, nil, hookCred); !errors.Is(err, nodes.ErrHookForbidden) {
				t.Errorf("%s tampered body: %v", c.scheme, err)
			}
		}
		// The connection without its secret proves nothing.
		if _, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Header: good, Body: body}, nil, map[string]any{}); !errors.Is(err, nodes.ErrHookForbidden) {
			t.Errorf("%s no key: %v", c.scheme, err)
		}
	}
	// A header of another scheme (sha1= where sha256= is expected).
	tr := hookTrigger(t, "hmac-sha256", "sha256=", "hex")
	other := sign(hookTrigger(t, "hmac-sha1", "sha1=", "hex").spec.Signature, "s3cret", body)
	h := http.Header{}
	h.Set("X-Sig", other.Get("X-Sig"))
	if _, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Header: h, Body: body}, nil, hookCred); !errors.Is(err, nodes.ErrHookForbidden) {
		t.Errorf("wrong scheme: %v", err)
	}
	// Errors never hold the secret.
	_, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Header: sign(tr.spec.Signature, "x", body), Body: body}, nil, hookCred)
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("error = %v", err)
	}
}

func TestTriggerHandshake(t *testing.T) {
	tr := hookTrigger(t, "hmac-sha256", "sha256=", "hex")
	ctx := context.Background()
	q := url.Values{"hub.mode": {"subscribe"}, "hub.verify_token": {"v-token"}, "hub.challenge": {"1158201444"}}
	res, err := tr.Hook(ctx, nodes.Delivery{Method: "GET", Query: q}, nil, hookCred)
	if err != nil || res.Answer != "1158201444" {
		t.Fatalf("right token: %q %v", res.Answer, err)
	}
	q.Set("hub.verify_token", "nope")
	if _, err := tr.Hook(ctx, nodes.Delivery{Method: "GET", Query: q}, nil, hookCred); !errors.Is(err, nodes.ErrHookForbidden) {
		t.Fatalf("wrong token: %v", err)
	}
	q.Set("hub.verify_token", "")
	if _, err := tr.Hook(ctx, nodes.Delivery{Method: "GET", Query: q}, nil, map[string]any{}); !errors.Is(err, nodes.ErrHookForbidden) {
		t.Fatalf("empty token on both sides: %v", err)
	}
	q = url.Values{"hub.mode": {"unsubscribe"}, "hub.verify_token": {"v-token"}, "hub.challenge": {"1"}}
	if _, err := tr.Hook(ctx, nodes.Delivery{Method: "GET", Query: q}, nil, hookCred); !errors.Is(err, nodes.ErrHookBadRequest) {
		t.Fatalf("wrong mode: %v", err)
	}
}

func TestTriggerFiltersAndIDs(t *testing.T) {
	tr := hookTrigger(t, "none", "", "hex")
	body := []byte(`{"events":[{"id":"1","kind":"a"},{"id":"2","kind":"b"},{"kind":"a"}]}`)
	ctx := context.Background()
	run := func(params map[string]any) nodes.HookResult {
		res, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Body: body}, params, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := run(nil); len(res.Events) != 2 || res.Received != 3 || res.IDs[0] != "1" || res.IDs[1] != "" {
		t.Errorf("default filter (a): %+v", res)
	}
	if res := run(map[string]any{"kinds": "b"}); len(res.Events) != 1 || res.Events[0]["id"] != "2" {
		t.Errorf("filter b: %+v", res)
	}
	if res := run(map[string]any{"kinds": "a, B"}); len(res.Events) != 3 {
		t.Errorf("filter a,b: %+v", res)
	}
	if res := run(map[string]any{"kinds": "all"}); len(res.Events) != 3 {
		t.Errorf("filter all: %+v", res)
	}
}

func TestTriggerEventsFailSafely(t *testing.T) {
	tr := hookTrigger(t, "none", "", "hex")
	ctx := context.Background()
	for name, body := range map[string]string{
		"throws":     `{"boom":true,"secretish":"tok-123"}`,
		"not a list": `{"events":"x"}`,
		"not JSON":   `{`,
	} {
		_, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Body: []byte(body)}, nil, nil)
		if err == nil || strings.Contains(err.Error(), "tok-123") {
			t.Errorf("%s: %v", name, err)
		}
	}
	start := time.Now()
	_, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Body: []byte(`{"loop":true}`)}, nil, nil)
	if err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("endless loop: %v after %s", err, time.Since(start))
	}
	many := `{"events":[` + strings.Repeat(`{"kind":"a"},`, maxEvents) + `{"kind":"a"}]}`
	if _, err := tr.Hook(ctx, nodes.Delivery{Method: "POST", Body: []byte(many)}, nil, nil); err == nil {
		t.Error("too many events accepted")
	}
	if _, err := tr.Hook(ctx, nodes.Delivery{Method: "PUT", Body: []byte(`{}`)}, nil, nil); !errors.Is(err, nodes.ErrHookBadRequest) {
		t.Errorf("PUT: %v", err)
	}
}

// A test run of the draft gets the sample event; a real one its event.
func TestTriggerExecute(t *testing.T) {
	tr := hookTrigger(t, "none", "", "hex")
	d := tr.Descriptor()
	if d.Kind != nodes.KindTrigger || d.Webhook != "module" || d.Sample["id"] != "p1" || len(d.Inputs) != 0 ||
		!strings.Contains(d.AgentHints, "/hooks/m/") {
		t.Fatalf("descriptor: %+v", d)
	}
	res, _ := tr.Execute(&fakeCtx{input: []domain.Item{{}}})
	if res["main"][0]["id"] != "p1" {
		t.Fatalf("sample: %v", res)
	}
	res, _ = tr.Execute(&fakeCtx{input: []domain.Item{{"id": "real"}}})
	if res["main"][0]["id"] != "real" {
		t.Fatalf("event: %v", res)
	}
}

func TestParseRejectsTriggers(t *testing.T) {
	base := hookYAML
	base = strings.NewReplacer("SCHEME", "hmac-sha256", "PREFIX", "x", "ENC", "hex").Replace(base)
	if _, err := Parse([]byte(base)); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"no signature":  strings.Replace(base, "    signature: {scheme: hmac-sha256, header: X-Sig, prefix: x, keyFrom: secret, encoding: hex}\n", "", 1),
		"bad scheme":    strings.Replace(base, "scheme: hmac-sha256", "scheme: md5", 1),
		"key not field": strings.Replace(base, "keyFrom: secret", "keyFrom: nope", 1),
		"verify field":  strings.Replace(base, "tokenFrom: verify", "tokenFrom: nope", 1),
		"events path":   strings.Replace(base, "events: events.js", "events: ../e.js", 1),
		"filter field":  strings.Replace(base, "field: kind}", "field: nope}", 1),
		"id field":      strings.Replace(base, "idField: id", "idField: nope", 1),
		"no output":     base[:strings.Index(base, "    output:")],
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Removing a module, or an update that drops a trigger, is refused while
// active workflows start with its triggers.
func TestTriggerInUse(t *testing.T) {
	y := strings.NewReplacer("SCHEME", "none", "PREFIX", "", "ENC", "hex").Replace(hookYAML)
	m := &Manager{Dir: t.TempDir(), Registry: nodes.NewRegistry(), JS: script.New(time.Second)}
	used := map[string]bool{}
	m.InUse = func(types []string) int {
		n := 0
		for _, t := range types {
			if used[t] {
				n++
			}
		}
		return n
	}
	if _, err := m.InstallArchive(zipOf(t, map[string]string{"module.yaml": y, "events.js": hookJS}), "", "test"); err != nil {
		t.Fatal(err)
	}
	if n, ok := m.Registry.Get("pinger.ping"); !ok {
		t.Fatal("trigger not registered")
	} else if _, hook := n.(nodes.HookTrigger); !hook {
		t.Fatal("not a HookTrigger")
	}
	used["pinger.ping"] = true
	if err := m.Remove("pinger"); err == nil || !strings.Contains(err.Error(), "deactivate") {
		t.Fatalf("remove while in use: %v", err)
	}
	// An update that keeps the trigger is fine; one that drops it is not.
	y2 := strings.Replace(y, "version: 1.0.0", "version: 1.1.0", 1)
	if _, err := m.InstallArchive(zipOf(t, map[string]string{"module.yaml": y2, "events.js": hookJS}), "", "test"); err != nil {
		t.Fatalf("update: %v", err)
	}
	y3 := strings.Replace(y2, "type: ping", "type: pong", 1)
	if _, err := m.InstallArchive(zipOf(t, map[string]string{"module.yaml": y3, "events.js": hookJS}), "", "test"); err == nil {
		t.Fatal("an update dropped a trigger in use")
	}
	used["pinger.ping"] = false
	if err := m.Remove("pinger"); err != nil {
		t.Fatal(err)
	}
}
