package modules

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"net/http"
	"sort"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

// Limits of a trigger's events script, per delivery.
const (
	eventsTimeout  = 2 * time.Second
	maxEvents      = 500
	maxEventBytes  = 64 << 10
	maxEventsBytes = 2 << 20
	maxChallenge   = 256
)

// hook is a trigger the service calls. It implements nodes.HookTrigger.
type hook struct{ trigger }

// trigger is what a module's triggers have in common.
type trigger struct {
	m    Manifest
	spec TriggerSpec
	code string // the events script
}

func (t *trigger) Descriptor() nodes.Descriptor {
	d := nodes.Descriptor{
		Type: t.m.typeOf(t.spec.Type, t.spec.As), Version: 1, DisplayName: t.spec.DisplayName, Description: t.spec.Description,
		Category: "trigger", Product: t.m.Product, Icon: t.spec.Icon, Brand: t.m.Brand, Kind: nodes.KindTrigger, Risk: nodes.RiskRead,
		Params: t.spec.Params, Outputs: []string{"main"}, Source: "module", Webhook: "module", Sample: t.sample(),
	}
	if d.Icon == "" {
		d.Icon = t.m.Icon
	}
	if d.Icon == "" {
		d.Icon = "webhook"
	}
	if d.Product == "" {
		d.Product = t.m.Name
	}
	t.m.dress(&d)
	if d.Params == nil {
		d.Params = []nodes.ParamSpec{}
	}
	if t.spec.Credential != "" {
		d.Credentials = []string{t.m.CredentialType(t.spec.Credential)}
	}
	d.AgentHints = strings.TrimSpace(t.spec.AgentHints + " " + t.hints())
	return d
}

// hints tells the assistant where the trigger listens and what its events hold.
func (t *trigger) hints() string {
	var fields []string
	for _, o := range t.spec.Output {
		f := o.Name
		if o.Description != "" {
			f += " (" + o.Description + ")"
		}
		fields = append(fields, f)
	}
	if t.spec.Poll != "" {
		return "The published and active workflow asks the service for news within seconds. Each event starts one run with a flat item: " +
			strings.Join(fields, ", ") + "."
	}
	h := "The service calls /hooks/m/<workflow id> (shown in the editor; works while the workflow is published and active); " +
		"set that address at the service. Each event starts one run with a flat item: " + strings.Join(fields, ", ") + "."
	if len(t.spec.IDField) > 0 {
		h += " An event seen before (same " + strings.Join(t.spec.IDField, " + ") + ") does not start a run again."
	}
	return h + " Test runs of the draft use the sample event."
}

func (t *trigger) sample() map[string]any {
	out := map[string]any{}
	for _, o := range t.spec.Output {
		out[o.Name] = o.Sample
	}
	return out
}

// Execute passes the event on. A run with no event (a test of the draft)
// gets the sample event, so the steps after it can be built.
func (t *hook) Execute(c nodes.Context) (nodes.Result, error) {
	in := c.Input()
	if len(in) == 0 || (len(in) == 1 && len(in[0]) == 0) {
		c.Log("no event: using the trigger's sample")
		return nodes.Main([]domain.Item{t.sample()}), nil
	}
	return nodes.Main(in), nil
}

// Hook handles one call of the service: the handshake for a GET, then the
// signature over the raw body, the events script and the filters.
func (t *hook) Hook(ctx context.Context, d nodes.Delivery, params, cred map[string]any) (nodes.HookResult, error) {
	if d.Method == http.MethodGet {
		return t.handshake(d, cred)
	}
	if d.Method != http.MethodPost {
		return nodes.HookResult{}, fmt.Errorf("%w: use POST", nodes.ErrHookBadRequest)
	}
	if err := t.verifySignature(d, cred); err != nil {
		return nodes.HookResult{}, err
	}
	var body any
	if len(d.Body) > 0 {
		if err := json.Unmarshal(d.Body, &body); err != nil {
			return nodes.HookResult{}, fmt.Errorf("%w: the body is not JSON", nodes.ErrHookBadRequest)
		}
	}
	query := map[string]any{}
	for k, v := range d.Query {
		if len(v) > 0 {
			query[k] = v[0]
		}
	}
	events, err := t.events(ctx, body, query, params)
	if err != nil {
		return nodes.HookResult{}, err
	}
	res := nodes.HookResult{Received: len(events)}
	for _, ev := range events {
		if !t.keep(ev, params) {
			continue
		}
		res.Events = append(res.Events, ev)
		res.IDs = append(res.IDs, t.id(ev))
	}
	return res, nil
}

func (t *trigger) handshake(d nodes.Delivery, cred map[string]any) (nodes.HookResult, error) {
	v := t.spec.Verify
	if v == nil {
		return nodes.HookResult{}, fmt.Errorf("%w: this trigger takes POST", nodes.ErrHookBadRequest)
	}
	if v.Query.Mode != "" && v.ExpectMode != "" && d.Query.Get(v.Query.Mode) != v.ExpectMode {
		return nodes.HookResult{}, fmt.Errorf("%w: unexpected mode", nodes.ErrHookBadRequest)
	}
	want := credString(cred, v.TokenFrom)
	got := d.Query.Get(v.Query.Token)
	if want == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return nodes.HookResult{}, fmt.Errorf("%w: the verify token does not match", nodes.ErrHookForbidden)
	}
	ch := d.Query.Get(v.Query.Challenge)
	if ch == "" || len(ch) > maxChallenge || strings.ContainsFunc(ch, func(r rune) bool { return r < 0x21 || r > 0x7e }) {
		return nodes.HookResult{}, fmt.Errorf("%w: missing or odd challenge", nodes.ErrHookBadRequest)
	}
	return nodes.HookResult{Answer: ch}, nil
}

// verifySignature checks the delivery's proof in constant time.
func (t *trigger) verifySignature(d nodes.Delivery, cred map[string]any) error {
	s := t.spec.Signature
	if s == nil || s.Scheme == "none" {
		return nil
	}
	key := credString(cred, s.KeyFrom)
	if key == "" {
		// A connection without the secret proves nothing: refuse rather
		// than accept anyone.
		return fmt.Errorf("%w: the connection has no %s", nodes.ErrHookForbidden, s.KeyFrom)
	}
	got := strings.TrimSpace(d.Header.Get(s.Header))
	if got == "" {
		return fmt.Errorf("%w: no %s header", nodes.ErrHookForbidden, s.Header)
	}
	if s.Scheme == "token" {
		if subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 {
			return fmt.Errorf("%w: wrong %s", nodes.ErrHookForbidden, s.Header)
		}
		return nil
	}
	if s.Prefix != "" {
		if !strings.HasPrefix(got, s.Prefix) {
			return fmt.Errorf("%w: %s has another scheme", nodes.ErrHookForbidden, s.Header)
		}
		got = got[len(s.Prefix):]
	}
	var h func() hash.Hash = sha256.New
	if s.Scheme == "hmac-sha1" {
		h = sha1.New
	}
	mac := hmac.New(h, []byte(key))
	mac.Write(d.Body)
	sum := mac.Sum(nil)
	var sent []byte
	var err error
	if s.Encoding == "base64" {
		sent, err = base64.StdEncoding.DecodeString(got)
	} else {
		sent, err = hex.DecodeString(strings.ToLower(got))
	}
	if err != nil || !hmac.Equal(sent, sum) {
		return fmt.Errorf("%w: the signature does not match", nodes.ErrHookForbidden)
	}
	return nil
}

// events runs the trigger's script on a verified body. It has no network
// (http.request fails), a short time limit, and bounded output.
func (t *trigger) events(ctx context.Context, body any, query, params map[string]any) ([]domain.Item, error) {
	ctx, cancel := context.WithTimeout(ctx, eventsTimeout)
	defer cancel()
	v, err := script.RunModule(ctx, t.code, map[string]any{"body": body, "query": query, "params": orEmpty(params)},
		func(map[string]any) (map[string]any, error) {
			return nil, errors.New("http.request is not available while reading events")
		}, nil, eventsTimeout)
	if err != nil {
		return nil, fmt.Errorf("events: %s", truncate(err.Error(), 200))
	}
	var list []any
	switch x := v.(type) {
	case nil:
		return nil, nil
	case []any:
		list = x
	case map[string]any:
		list = []any{x}
	default:
		return nil, errors.New("events: execute must return a list of objects")
	}
	if len(list) > maxEvents {
		return nil, fmt.Errorf("events: more than %d events in one delivery", maxEvents)
	}
	out := make([]domain.Item, 0, len(list))
	total := 0
	for i, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("events: event %d is not an object", i)
		}
		b, err := json.Marshal(m)
		if err != nil {
			return nil, fmt.Errorf("events: event %d: %v", i, err)
		}
		if len(b) > maxEventBytes {
			return nil, fmt.Errorf("events: event %d is larger than %d KB", i, maxEventBytes>>10)
		}
		if total += len(b); total > maxEventsBytes {
			return nil, fmt.Errorf("events: more than %d MB of events", maxEventsBytes>>20)
		}
		var clean domain.Item // plain JSON values only
		_ = json.Unmarshal(b, &clean)
		out = append(out, clean)
	}
	return out, nil
}

// keep applies the filters the person chose.
func (t *trigger) keep(ev domain.Item, params map[string]any) bool {
	for _, f := range t.spec.Filters {
		want := filterValues(params[f.Param], t.defaultOf(f.Param))
		if want == nil {
			continue
		}
		if !want[strings.ToLower(script.Stringify(ev[f.Field]))] {
			return false
		}
	}
	return true
}

func (t *trigger) defaultOf(param string) any {
	for _, p := range t.spec.Params {
		if p.Name == param {
			return p.Default
		}
	}
	return nil
}

// filterValues reads a filter setting: "a, b" or a list. nil keeps all.
func filterValues(v, def any) map[string]bool {
	if v == nil || v == "" {
		v = def
	}
	var parts []string
	switch x := v.(type) {
	case string:
		parts = strings.Split(x, ",")
	case []any:
		for _, e := range x {
			parts = append(parts, script.Stringify(e))
		}
	default:
		return nil
	}
	out := map[string]bool{}
	for _, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "all" || p == "*" {
			return nil
		}
		if p != "" {
			out[p] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// id is the event's id for deduplication: the IDField values joined.
func (t *trigger) id(ev domain.Item) string {
	if len(t.spec.IDField) == 0 {
		return ""
	}
	parts := make([]string, len(t.spec.IDField))
	has := false
	for i, f := range t.spec.IDField {
		if v, ok := ev[f]; ok && v != nil && v != "" {
			parts[i] = script.Stringify(v)
			has = has || i == 0
		}
	}
	if !has {
		return "" // no id: never deduplicated
	}
	return strings.Join(parts, "\x00")
}

func credString(cred map[string]any, field string) string {
	if field == "" || cred == nil {
		return ""
	}
	v, ok := cred[field]
	if !ok || v == nil {
		return ""
	}
	return script.Stringify(v)
}

// triggerTypes lists the step types of a manifest's triggers.
func triggerTypes(man Manifest) []string {
	out := make([]string, 0, len(man.Triggers))
	for _, t := range man.Triggers {
		out = append(out, man.typeOf(t.Type, t.As))
	}
	sort.Strings(out)
	return out
}
