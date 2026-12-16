package native

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
)

func httpRequest() nodes.Node {
	return define(nodes.Descriptor{
		Type: "http.request", DisplayName: "HTTP call", Category: "http", Icon: "globe", Risk: nodes.RiskWrite, Check: true,
		Description: "Calls any REST API or web page.",
		Credentials: []string{"httpBearer", "httpHeader", "httpBasic", "httpQuery"},
		Params: []nodes.ParamSpec{
			{Name: "method", Label: "Method", Type: nodes.TOptions, Default: "GET", Options: []nodes.Option{
				{Value: "GET", Label: "GET"}, {Value: "POST", Label: "POST"}, {Value: "PUT", Label: "PUT"},
				{Value: "PATCH", Label: "PATCH"}, {Value: "DELETE", Label: "DELETE"}, {Value: "HEAD", Label: "HEAD"}}},
			{Name: "url", Label: "URL", Type: nodes.TString, Required: true, Placeholder: "https://api.example.com/orders"},
			{Name: "query", Label: "Query parameters", Type: nodes.TKeyValue},
			{Name: "headers", Label: "Headers", Type: nodes.TKeyValue},
			{Name: "bodyType", Label: "Body", Type: nodes.TOptions, Default: "none", NoExpr: true, Options: []nodes.Option{
				{Value: "none", Label: "None"}, {Value: "json", Label: "JSON"}, {Value: "form", Label: "Form URL-encoded"}, {Value: "raw", Label: "Raw"}}},
			{Name: "json", Label: "JSON body", Type: nodes.TJSON, ShowIf: map[string][]string{"bodyType": {"json"}},
				Placeholder: `{"name": "{{ $json.name }}"}`},
			{Name: "form", Label: "Form fields", Type: nodes.TKeyValue, ShowIf: map[string][]string{"bodyType": {"form"}}},
			{Name: "raw", Label: "Raw body", Type: nodes.TString, Multiline: true, ShowIf: map[string][]string{"bodyType": {"raw"}}},
			{Name: "contentType", Label: "Content-Type", Type: nodes.TString, ShowIf: map[string][]string{"bodyType": {"raw"}}, Placeholder: "text/plain"},
			{Name: "splitArray", Label: "Split JSON arrays into items", Type: nodes.TBoolean, Default: true, NoExpr: true},
			{Name: "asFile", Label: "Save the response as a file", Type: nodes.TBoolean, Default: false, NoExpr: true,
				Description: "For downloads (PDF, images, spreadsheets): the body goes to a file field instead of being read as JSON or text."},
			{Name: "fullResponse", Label: "Include status and headers", Type: nodes.TBoolean, Default: false, NoExpr: true},
			{Name: "neverError", Label: "Do not fail on 4xx/5xx", Type: nodes.TBoolean, Default: false, NoExpr: true},
			{Name: "timeout", Label: "Timeout (seconds)", Type: nodes.TNumber, Default: 60, NoExpr: true},
			concurrencyParam(),
		},
		AgentHints: `Runs once per input item. JSON responses: an object becomes one item; an array becomes one item per element when splitArray=true. Text responses become {"data": "..."}. asFile=true puts the body in a file object at "file" ({fileName, mimeType, size, data Base64}; see Read a file) for downloads. Example: {"method":"POST","url":"https://api.example.com/x","bodyType":"json","json":"{\"id\": {{ $json.id }}}"}. For auth, set the node "credential" to a credential id of type httpBearer/httpHeader/httpBasic/httpQuery (ask the user to create it with request_credential). Never put secrets in params. An application of the workspace is reached by its name as the host, e.g. "http://myapp:8080/health" (no domain needed, the port is the one it listens on inside its container).`,
	}, func(c nodes.Context) (nodes.Result, error) {
		credType, cred, err := c.Credential()
		if err != nil {
			return nil, err
		}
		timeout := intParam(c, "timeout", 60)
		client := &http.Client{Timeout: time.Duration(timeout) * time.Second, Transport: dialTransport(c.Dial)}
		defer client.CloseIdleConnections()
		split, _ := c.Bool("splitArray", 0)
		full, _ := c.Bool("fullResponse", 0)
		never, _ := c.Bool("neverError", 0)
		asFile, _ := c.Bool("asFile", 0)
		out, err := perItem(c, intParam(c, "concurrency", 1), func(i int, _ domain.Item) ([]domain.Item, error) {
			method, _ := c.String("method", i)
			rawURL, err := c.String("url", i)
			if err != nil {
				return nil, err
			}
			u, err := url.Parse(strings.TrimSpace(rawURL))
			if err != nil || u.Scheme == "" || u.Host == "" {
				return nil, fmt.Errorf("invalid URL %q", rawURL)
			}
			q := u.Query()
			for _, kv := range kvList(c, "query", i) {
				q.Add(kv[0], kv[1])
			}
			var body io.Reader
			contentType := ""
			bodyType, _ := c.String("bodyType", i)
			switch bodyType {
			case "json":
				v, err := c.Param("json", i)
				if err != nil {
					return nil, err
				}
				var b []byte
				if s, ok := v.(string); ok {
					if !json.Valid([]byte(s)) {
						return nil, fmt.Errorf("JSON body is not valid JSON: %s", truncate(s, 200))
					}
					b = []byte(s)
				} else {
					b, _ = json.Marshal(v)
				}
				body, contentType = bytes.NewReader(b), "application/json"
			case "form":
				f := url.Values{}
				for _, kv := range kvList(c, "form", i) {
					f.Add(kv[0], kv[1])
				}
				body, contentType = strings.NewReader(f.Encode()), "application/x-www-form-urlencoded"
			case "raw":
				s, _ := c.String("raw", i)
				ct, _ := c.String("contentType", i)
				body, contentType = strings.NewReader(s), ct
			}
			switch credType {
			case "httpQuery":
				q.Set(credString(cred, "name"), credString(cred, "value"))
			}
			if m := strings.ToUpper(method); c.Check() && m != "" && m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions {
				// Reading goes ahead in a check run; a call that may change
				// something on the other side is only announced. The address
				// is shown without its query, which may hold a key.
				return []domain.Item{{"url": u.Scheme + "://" + u.Host + u.Path, "method": m, "changed": true, "action": m + " request"}}, nil
			}
			u.RawQuery = q.Encode()
			req, err := http.NewRequestWithContext(c.Ctx(), method, u.String(), body)
			if err != nil {
				return nil, err
			}
			if contentType != "" {
				req.Header.Set("Content-Type", contentType)
			}
			req.Header.Set("User-Agent", "capivaraflow")
			for _, kv := range kvList(c, "headers", i) {
				req.Header.Set(kv[0], kv[1])
			}
			switch credType {
			case "httpBearer":
				req.Header.Set("Authorization", "Bearer "+credString(cred, "token"))
			case "httpHeader":
				req.Header.Set(credString(cred, "name"), credString(cred, "value"))
			case "httpBasic":
				req.SetBasicAuth(credString(cred, "user"), credString(cred, "password"))
			}
			resp, err := client.Do(req)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			raw, err := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
			if err != nil {
				return nil, err
			}
			if asFile && (resp.StatusCode < 400 || never) {
				if len(raw) > core.FileMaxBytes {
					return nil, fmt.Errorf("the download is larger than %d MB", core.FileMaxBytes>>20)
				}
				it := domain.Item{"file": core.NewFile(downloadName(resp, u), resp.Header.Get("Content-Type"), raw)}
				if full {
					it["statusCode"] = resp.StatusCode
				}
				return []domain.Item{it}, nil
			}
			var parsed any
			isJSON := strings.Contains(resp.Header.Get("Content-Type"), "json") || json.Valid(bytes.TrimSpace(raw))
			if isJSON && len(bytes.TrimSpace(raw)) > 0 {
				if err := json.Unmarshal(raw, &parsed); err != nil {
					parsed = string(raw)
				}
			} else {
				parsed = string(raw)
			}
			if resp.StatusCode >= 400 && !never {
				return nil, statusErr(resp.StatusCode, parsed)
			}
			if full {
				h := map[string]any{}
				for k := range resp.Header {
					h[strings.ToLower(k)] = resp.Header.Get(k)
				}
				return []domain.Item{{"statusCode": resp.StatusCode, "headers": h, "body": parsed}}, nil
			}
			switch x := parsed.(type) {
			case map[string]any:
				return []domain.Item{x}, nil
			case []any:
				if !split {
					return []domain.Item{{"data": x}}, nil
				}
				items := make([]domain.Item, 0, len(x))
				for _, e := range x {
					if m, ok := e.(map[string]any); ok {
						items = append(items, m)
					} else {
						items = append(items, domain.Item{"value": e})
					}
				}
				return items, nil
			default:
				return []domain.Item{{"data": x, "statusCode": resp.StatusCode}}, nil
			}
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

// kvList evaluates a keyvalue parameter ([{name, value}]) for item i.
func kvList(c nodes.Context, param string, i int) [][2]string {
	raw, _ := c.Raw(param).([]any)
	var out [][2]string
	for _, r := range raw {
		m, ok := r.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if name == "" {
			continue
		}
		val := fmt.Sprint(m["value"])
		if s, ok := m["value"].(string); ok {
			v, err := c.Template(s, i)
			if err == nil {
				val = stringify(v)
			}
		}
		out = append(out, [2]string{name, val})
	}
	return out
}

func stringify(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case map[string]any, []any:
		b, _ := json.Marshal(x)
		return string(b)
	}
	return fmt.Sprint(v)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// downloadName is the file name a server suggests, else the URL's last part.
func downloadName(resp *http.Response, u *url.URL) string {
	if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
		return path.Base(params["filename"])
	}
	if b := path.Base(u.Path); b != "." && b != "/" && b != "" {
		return b
	}
	return "download"
}

// dialTransport is the default transport with connections opened by dial
// (nodes.Context.Dial), so a host that names an application of the
// workspace reaches it. Such a single-label name skips any proxy, which
// could not resolve it; other hosts keep the environment's proxy and TLS.
func dialTransport(dial func(ctx context.Context, addr string) (net.Conn, error)) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) { return dial(ctx, addr) }
	t.Proxy = func(r *http.Request) (*url.URL, error) {
		if h := r.URL.Hostname(); h != "" && !strings.Contains(h, ".") && net.ParseIP(h) == nil {
			return nil, nil
		}
		return http.ProxyFromEnvironment(r)
	}
	return t
}
