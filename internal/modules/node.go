package modules

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

const (
	requestTimeout = 60 * time.Second
	maxBody        = 8 << 20
)

// node is one step type of a module.
type node struct {
	m      Manifest
	spec   NodeSpec
	code   string // the script, when the step has one
	js     *script.Engine
	client *http.Client
	// insecure does not check certificates: only for the person's own server,
	// when its connection says so.
	insecure *http.Client
}

func (n *node) Descriptor() nodes.Descriptor {
	d := nodes.Descriptor{
		Type: n.m.typeOf(n.spec.Type, n.spec.As), Version: 1, DisplayName: n.spec.DisplayName, Description: n.spec.Description,
		Category: n.spec.Category, Product: n.m.Product, Icon: n.spec.Icon, Brand: n.m.Brand, Kind: nodes.KindAction, Risk: n.spec.Risk,
		Params: n.spec.Params, Inputs: []string{"main"}, Outputs: []string{"main"}, AgentHints: n.spec.AgentHints, Source: "module",
	}
	if d.Category == "" {
		d.Category = "http"
	}
	if d.Icon == "" {
		d.Icon = n.m.Icon
	}
	if d.Icon == "" {
		d.Icon = "puzzle"
	}
	if d.Product == "" {
		d.Product = n.m.Name
	}
	n.m.dress(&d)
	if d.Params == nil {
		d.Params = []nodes.ParamSpec{}
	}
	if n.spec.Credential != "" {
		d.Credentials = []string{n.m.CredentialType(n.spec.Credential)}
	}
	return d
}

func (n *node) Execute(c nodes.Context) (nodes.Result, error) {
	var cred map[string]any
	if n.spec.Credential != "" {
		_, data, err := c.Credential()
		if err != nil {
			return nil, err
		}
		if data == nil {
			return nil, fmt.Errorf("choose a %s connection for this step", n.spec.Credential)
		}
		cred = data
	}
	// A failure stays on its own item when the step continues on errors.
	out, err := nodes.PerItem(c, c.Input(), 1, func(i int, item domain.Item) ([]domain.Item, error) {
		return n.runItem(c, i, item, cred)
	})
	if err != nil {
		return nil, err
	}
	return nodes.Main(out), nil
}

func (n *node) runItem(c nodes.Context, i int, item domain.Item, cred map[string]any) ([]domain.Item, error) {
	params := map[string]any{}
	for _, p := range n.spec.Params {
		v, err := c.Param(p.Name, i)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.Name, err)
		}
		params[p.Name] = v
	}
	ctx := reaching(c.Ctx(), n.m.credential(n.spec.Credential), cred)
	if n.code != "" {
		v, err := script.RunModule(ctx, n.code, map[string]any{"json": item, "params": params, "credential": cred, "step": n.spec.Type},
			func(req map[string]any) (map[string]any, error) { return n.do(ctx, req) },
			func(s string) { c.Log("%s", s) }, time.Duration(cmp.Or(n.spec.MaxMinutes, 5))*time.Minute)
		if err != nil {
			return nil, err
		}
		return toItems(v), nil
	}
	env := &script.Env{JSON: item, Globals: map[string]any{"params": params, "credential": orEmpty(cred)}}
	r := n.spec.Request
	str := func(s string) (string, error) {
		v, err := n.js.Template(ctx, s, env)
		return script.Stringify(v), err
	}
	req := map[string]any{}
	var err error
	if req["method"], err = str(r.Method); err != nil {
		return nil, err
	}
	if req["url"], err = str(r.URL); err != nil {
		return nil, err
	}
	for k, m := range map[string]map[string]string{"headers": r.Headers, "query": r.Query} {
		out := map[string]any{}
		for name, tpl := range m {
			v, err := str(tpl)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", k, name, err)
			}
			if v != "" {
				out[name] = v
			}
		}
		req[k] = out
	}
	if r.Body != nil {
		body, err := n.render(ctx, r.Body, env)
		if err != nil {
			return nil, fmt.Errorf("body: %w", err)
		}
		req["body"] = body
	}
	res, err := n.do(ctx, req)
	if err != nil {
		return nil, err
	}
	if st, _ := res["status"].(int); st >= 400 {
		return nil, fmt.Errorf("%s answered %d: %s", hostOf(fmt.Sprint(req["url"])), st, truncate(script.Stringify(res["body"]), 300))
	}
	if r.Output == "" {
		return toItems(res["body"]), nil
	}
	env.Globals["response"] = res
	v, err := n.js.Template(ctx, r.Output, env)
	if err != nil {
		return nil, fmt.Errorf("output: %w", err)
	}
	return toItems(v), nil
}

// render resolves {{ }} in every string of a request body, keeping types
// when a string is a single expression.
func (n *node) render(ctx context.Context, v any, env *script.Env) (any, error) {
	switch x := v.(type) {
	case string:
		return n.js.Template(ctx, x, env)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			r, err := n.render(ctx, e, env)
			if err != nil {
				return nil, err
			}
			if _, tpl := e.(string); tpl && (r == nil || r == "") {
				continue // a setting left empty is left out, not sent as ""
			}
			out[k] = r
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			r, err := n.render(ctx, e, env)
			if err != nil {
				return nil, err
			}
			out[i] = r
		}
		return out, nil
	}
	return v, nil
}

// do performs a request for the module: only to its hosts, over HTTPS
// (plain HTTP only for localhost while developing), with a size limit.
func (n *node) do(ctx context.Context, req map[string]any) (map[string]any, error) {
	u, err := url.Parse(fmt.Sprint(req["url"]))
	if err != nil || u.Host == "" {
		return nil, errors.New("the address of the request is not a valid URL") // it may hold a secret: not echoed
	}
	if err := n.check(ctx, u); err != nil {
		return nil, err
	}
	query := nodes.QueryOf(u)
	if q, ok := req["query"].(map[string]any); ok {
		for _, k := range slices.Sorted(maps.Keys(q)) {
			query.Set(k, script.Stringify(q[k]))
		}
	}
	u.RawQuery = query.Encode()
	method := strings.ToUpper(fmt.Sprint(req["method"]))
	if method == "" || method == "<NIL>" {
		method = http.MethodGet
	}
	var body io.Reader
	ctype := ""
	switch b := req["body"].(type) {
	case nil:
	case string:
		body = strings.NewReader(b)
	default:
		data, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		body, ctype = bytes.NewReader(data), "application/json"
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	hr, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	hr.Header.Set("User-Agent", "capivaraflow-module/"+n.m.Module)
	if ctype != "" {
		hr.Header.Set("Content-Type", ctype)
	}
	if h, ok := req["headers"].(map[string]any); ok {
		for k, v := range h {
			hr.Header.Set(k, script.Stringify(v))
		}
	}
	client := n.client
	if own := ownServer(ctx); own != nil && own.skipTLS && own.is(u) && n.insecure != nil {
		client = n.insecure
	}
	resp, err := client.Do(hr)
	if err != nil {
		// The error of a request holds its whole address, and some services
		// take the secret in it.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("could not reach %s: %w", u.Host, err)
	}
	defer resp.Body.Close()
	most, cut := maxBody, false
	if m, ok := toInt(req["maxBytes"]); ok && m > 0 && m < maxBody {
		most, cut = m, true // the script asked for the start of a long answer
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(most)+1))
	if err != nil {
		return nil, err
	}
	if cut && len(data) > most {
		data = data[:most]
	}
	if len(data) > maxBody {
		return nil, fmt.Errorf("the answer from %s is larger than %d MB", u.Host, maxBody>>20)
	}
	headers := map[string]any{}
	for k := range resp.Header {
		headers[strings.ToLower(k)] = resp.Header.Get(k)
	}
	var parsed any = string(data)
	var js any
	if raw, _ := req["text"].(bool); !raw && json.Unmarshal(data, &js) == nil {
		parsed = js
	}
	return map[string]any{"status": resp.StatusCode, "headers": headers, "body": parsed}, nil
}

func (n *node) check(ctx context.Context, u *url.URL) error {
	host := u.Hostname()
	if own := ownServer(ctx); own != nil && own.is(u) {
		return nil
	}
	if !n.m.Allowed(host) {
		return fmt.Errorf("module %s may not call %s (its hosts: %s)", n.m.Module, host, strings.Join(n.m.Hosts, ", "))
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1")) {
		return errors.New("module requests must use https")
	}
	return nil
}

// newClient follows redirects only to hosts the module may call, and every
// connection passes the outbound guard (internal/netguard).
func newClient(n *node, tr http.RoundTripper) *http.Client {
	return &http.Client{Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return n.check(req.Context(), req.URL)
	}}
}

// newInsecureClient does not check certificates, so it goes nowhere but the
// server of the connection, redirects included.
func newInsecureClient(tr http.RoundTripper) *http.Client {
	return &http.Client{Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if own := ownServer(req.Context()); own == nil || !own.is(req.URL) {
			return fmt.Errorf("a server whose certificate is not checked may not redirect to %s", req.URL.Host)
		}
		return nil
	}}
}

func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case int64:
		return int(x), true
	case float64:
		return int(x), true
	}
	return 0, false
}

func toItems(v any) []domain.Item {
	switch x := v.(type) {
	case nil:
		return nil
	case map[string]any:
		return []domain.Item{x}
	case []any:
		out := make([]domain.Item, 0, len(x))
		for _, e := range x {
			if m, ok := e.(map[string]any); ok {
				out = append(out, m)
			} else {
				out = append(out, domain.Item{"value": e})
			}
		}
		return out
	}
	return []domain.Item{{"value": v}}
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func hostOf(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return u.Host
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
