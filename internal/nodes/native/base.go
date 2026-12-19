// Package native implements integrations written in Go: HTTP, AI, SSH,
// shell, messaging, e-mail and infrastructure tools.
package native

import (
	"bytes"
	"capivaraflow/internal/netguard"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

type fn struct {
	d    nodes.Descriptor
	exec func(c nodes.Context) (nodes.Result, error)
}

func (f fn) Descriptor() nodes.Descriptor                  { return f.d }
func (f fn) Execute(c nodes.Context) (nodes.Result, error) { return f.exec(c) }

func define(d nodes.Descriptor, exec func(c nodes.Context) (nodes.Result, error)) nodes.Node {
	if d.Version == 0 {
		d.Version = 1
	}
	d.Source = "native"
	if d.Kind == "" {
		d.Kind = nodes.KindAction
	}
	if d.Inputs == nil {
		d.Inputs = []string{"main"}
	}
	if d.Outputs == nil {
		d.Outputs = []string{"main"}
	}
	return fn{d: d, exec: exec}
}

// All returns every native node.
func All() []nodes.Node {
	return append(append([]nodes.Node{
		httpRequest(), llmNode(), sshCommand(),
		aiClassify(), aiExtract(), aiSentiment(), aiSummarize(), aiTranslate(), aiAgent(),
		telegramSend(), telegramTrigger(), slackWebhook(), discordWebhook(), emailSend(), emailRead(), emailTrigger(), redisRun(), mongoRun(),
		jenkinsBuild(), awxLaunch(),
		ctrContainer(), ctrImage(), jobNode(), gitFetch(), imageBuild(),
		speechNode(), alignNode(), imageNode(), videoNode(), animateNode(),
		dockerContainer(), dockerExec(), dockerImage(), dockerNetwork(), dockerVolume(),
	}, append(tableNodes(), sshModules()...)...), append(sqlNodes(), infraSteps()...)...)
}

// Credentials returns the credential types used by native nodes.
func Credentials() []nodes.CredentialType {
	s := func(name, label string) nodes.ParamSpec {
		return nodes.ParamSpec{Name: name, Label: label, Type: nodes.TString, Required: true}
	}
	secret := func(name, label string) nodes.ParamSpec {
		return nodes.ParamSpec{Name: name, Label: label, Type: nodes.TString, Required: true, Secret: true}
	}
	return []nodes.CredentialType{
		{Name: "httpBearer", DisplayName: "Bearer token", Icon: "key-round", Fields: []nodes.ParamSpec{secret("token", "Token")}, Secret: []string{"token"}},
		{Name: "httpHeader", DisplayName: "Header auth", Icon: "key-round", Fields: []nodes.ParamSpec{s("name", "Header name"), secret("value", "Header value")}, Secret: []string{"value"}},
		{Name: "httpBasic", DisplayName: "Basic auth", Icon: "key-round", Fields: []nodes.ParamSpec{s("user", "User"), secret("password", "Password")}, Secret: []string{"password"}},
		{Name: "httpQuery", DisplayName: "Query auth", Icon: "key-round", Fields: []nodes.ParamSpec{s("name", "Parameter name"), secret("value", "Value")}, Secret: []string{"value"}},
		{Name: "ssh", DisplayName: "SSH", Icon: "server", Fields: []nodes.ParamSpec{
			s("host", "Host"), {Name: "port", Label: "Port", Type: nodes.TNumber, Default: 22}, s("username", "Username"),
			{Name: "password", Label: "Password", Type: nodes.TString, Secret: true},
			{Name: "privateKey", Label: "Private key (PEM)", Type: nodes.TString, Multiline: true, Secret: true},
			{Name: "passphrase", Label: "Key passphrase", Type: nodes.TString, Secret: true},
			{Name: "hostKey", Label: "Host key fingerprint (SHA256:...)", Type: nodes.TString,
				Description: "Recommended. When empty the host key is not verified."},
		}, Secret: []string{"password", "privateKey", "passphrase"}},
		{Name: "postgres", DisplayName: "PostgreSQL database", Icon: "database", Fields: []nodes.ParamSpec{
			s("host", "Host"), {Name: "port", Label: "Port", Type: nodes.TString, Placeholder: "5432"},
			s("database", "Database"), s("user", "User"), secret("password", "Password"),
			{Name: "insecure", Label: "Without TLS", Type: nodes.TBoolean, Description: "Only for servers on a private network."}}, Secret: []string{"password"}},
		{Name: "mysql", DisplayName: "MySQL / MariaDB database", Icon: "database", Fields: []nodes.ParamSpec{
			s("host", "Host"), {Name: "port", Label: "Port", Type: nodes.TString, Placeholder: "3306"},
			s("database", "Database"), s("user", "User"), secret("password", "Password"),
			{Name: "tls", Label: "Use TLS", Type: nodes.TBoolean}}, Secret: []string{"password"}},
		{Name: "dockerHost", DisplayName: "Docker host", Icon: "box", Fields: []nodes.ParamSpec{
			{Name: "host", Label: "Address", Type: nodes.TString, Placeholder: "unix:///var/run/docker.sock", Description: "unix:///path/to/docker.sock or tcp://host:2375. Access to a Docker daemon is equivalent to root on its host."}}},
		{Name: "dockerRegistry", DisplayName: "Container registry", Icon: "layers", Fields: []nodes.ParamSpec{
			{Name: "server", Label: "Registry", Type: nodes.TString, Placeholder: "ghcr.io", Description: "Empty means Docker Hub. Applications, jobs and image builds of this workspace pull images from this registry with this login by themselves."},
			s("username", "Username"), secret("password", "Password or token")}, Secret: []string{"password"}},
		{Name: "telegramApi", DisplayName: "Telegram bot", Icon: "send", Fields: []nodes.ParamSpec{secret("token", "Bot token")}, Secret: []string{"token"}},
		{Name: "slackWebhook", DisplayName: "Slack incoming webhook", Icon: "message-square", Fields: []nodes.ParamSpec{secret("url", "Webhook URL")}, Secret: []string{"url"}},
		{Name: "discordWebhook", DisplayName: "Discord webhook", Icon: "message-square", Fields: []nodes.ParamSpec{secret("url", "Webhook URL")}, Secret: []string{"url"}},
		{Name: "smtp", DisplayName: "SMTP", Icon: "mail", Fields: []nodes.ParamSpec{
			s("host", "Host"), {Name: "port", Label: "Port", Type: nodes.TNumber, Default: 587}, s("username", "Username"),
			secret("password", "Password"), s("from", "From address"),
			{Name: "security", Label: "Security", Type: nodes.TOptions, Default: "starttls", Options: []nodes.Option{
				{Value: "starttls", Label: "STARTTLS"}, {Value: "tls", Label: "TLS"}, {Value: "none", Label: "None"}}},
		}, Secret: []string{"password"}},
		{Name: "imap", DisplayName: "Mailbox (IMAP)", Icon: "mail", Fields: []nodes.ParamSpec{
			{Name: "host", Label: "Host", Type: nodes.TString, Required: true, Placeholder: "imap.example.com"},
			{Name: "port", Label: "Port", Type: nodes.TNumber, Default: 993}, s("username", "Username"),
			{Name: "password", Label: "Password", Type: nodes.TString, Secret: true, Required: true,
				Description: "Where the mailbox has two-step sign-in, an app password created for capivaraflow."},
			{Name: "security", Label: "Security", Type: nodes.TOptions, Default: "tls", Options: []nodes.Option{
				{Value: "tls", Label: "TLS"}, {Value: "starttls", Label: "STARTTLS"}, {Value: "none", Label: "None"}}},
			{Name: "insecure", Label: "Skip TLS verification", Type: nodes.TBoolean, Default: false},
		}, Secret: []string{"password"}},
		{Name: "redis", DisplayName: "Redis", Icon: "database", Fields: []nodes.ParamSpec{
			{Name: "host", Label: "Host", Type: nodes.TString, Required: true, Placeholder: "redis.example.com"},
			{Name: "port", Label: "Port", Type: nodes.TNumber, Default: 6379}, s("username", "Username"),
			{Name: "password", Label: "Password", Type: nodes.TString, Secret: true},
			{Name: "database", Label: "Database number", Type: nodes.TNumber, Default: 0},
			{Name: "tls", Label: "Use TLS", Type: nodes.TBoolean, Default: false},
		}, Secret: []string{"password"}},
		{Name: "mongodb", DisplayName: "MongoDB", Icon: "database", Fields: []nodes.ParamSpec{
			{Name: "uri", Label: "Connection address", Type: nodes.TString, Secret: true, Required: true, Placeholder: "mongodb+srv://user:password@cluster.example.net",
				Description: "The address the database gives for applications, with the user and password in it."},
			{Name: "database", Label: "Database", Type: nodes.TString, Required: true},
		}, Secret: []string{"uri"}},
		{Name: "jenkins", DisplayName: "Jenkins", Icon: "hammer", Fields: []nodes.ParamSpec{
			s("url", "Jenkins URL"), s("username", "Username"), secret("apiToken", "API token")}, Secret: []string{"apiToken"}},
		{Name: "awx", DisplayName: "AWX / Ansible Automation Platform", Icon: "workflow", Fields: []nodes.ParamSpec{
			s("url", "AWX URL"), secret("token", "OAuth2 token"),
			{Name: "insecure", Label: "Skip TLS verification", Type: nodes.TBoolean, Default: false}}, Secret: []string{"token"}},
	}
}

// httpClient is for the integrations' own requests (Jenkins, AWX, chat
// services...): through the outbound guard, since their addresses come from
// connections and steps.
var httpClient = netguard.Client(5 * time.Minute)

// doJSON sends a request with an optional JSON body and decodes the reply.
func doJSON(ctx context.Context, client *http.Client, method, url string, headers map[string]string, body any) (int, any, http.Header, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, r)
	if err != nil {
		return 0, nil, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if client == nil {
		client = httpClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
	if err != nil {
		return resp.StatusCode, nil, resp.Header, err
	}
	var parsed any
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &parsed); err != nil {
			parsed = string(raw)
		}
	}
	return resp.StatusCode, parsed, resp.Header, nil
}

func statusErr(code int, body any) error {
	s := fmt.Sprint(body)
	if b, err := json.Marshal(body); err == nil {
		s = string(b)
	}
	if len(s) > 500 {
		s = s[:500] + "…"
	}
	return fmt.Errorf("HTTP %d: %s", code, s)
}

func credString(m map[string]any, key string) string {
	if v, ok := m[key]; ok && v != nil {
		return strings.TrimSpace(fmt.Sprint(v))
	}
	return ""
}

// perItem runs f for every input item with bounded concurrency while keeping
// the output order. Goroutines make slow APIs or SSH hosts run in parallel.
//
// When the step has continue_on_error, a failure stays on its own item: that
// item goes on as its input plus "error" (after the step's retries, made for
// that item alone), and the items that worked keep their results. Without
// it, the first failure fails the step, as before.
func perItem(c nodes.Context, concurrency int, f func(i int, it domain.Item) ([]domain.Item, error)) ([]domain.Item, error) {
	return perItemOf(c, c.Input(), concurrency, f)
}

// perItemOf is perItem over the given items instead of the step's input.
func perItemOf(c nodes.Context, in []domain.Item, concurrency int, f func(i int, it domain.Item) ([]domain.Item, error)) ([]domain.Item, error) {
	if len(in) == 0 {
		in = []domain.Item{{}}
	}
	if concurrency < 1 {
		concurrency = 1
	}
	node := c.Node()
	keepGoing := node.ContinueOnFail
	// The engine retries the whole step when it fails; with keepGoing the
	// step does not fail, so the retries are made here, item by item.
	attempts := 1
	if keepGoing {
		attempts = min(node.RetryOnFail+1, 5)
	}
	ctx := c.Ctx()
	results := make([][]domain.Item, len(in))
	errs := make([]error, len(in))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, it := range in {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, it domain.Item) {
			defer wg.Done()
			defer func() { <-sem }()
			for a := 0; a < attempts; a++ {
				if a > 0 {
					select {
					case <-time.After(time.Duration(a) * time.Second):
					case <-ctx.Done():
						return
					}
				}
				results[i], errs[i] = safeItem(f, i, it)
				if errs[i] == nil || ctx.Err() != nil {
					return
				}
			}
		}(i, it)
	}
	wg.Wait()
	// A stopped run is not an item's failure: the step stops.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []domain.Item
	for i := range in {
		if errs[i] != nil {
			if keepGoing {
				failed := domain.Item{}
				for k, v := range in[i] {
					failed[k] = v
				}
				failed["error"] = errs[i].Error()
				out = append(out, failed)
				continue
			}
			if len(in) > 1 {
				return nil, fmt.Errorf("item %d: %w", i, errs[i])
			}
			return nil, errs[i]
		}
		out = append(out, results[i]...)
	}
	return out, nil
}

// safeItem runs f for one item. A panic in a goroutine would stop the whole
// server: it becomes that item's error instead.
func safeItem(f func(i int, it domain.Item) ([]domain.Item, error), i int, it domain.Item) (out []domain.Item, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("internal error: %v", r)
		}
	}()
	return f(i, it)
}

func concurrencyParam() nodes.ParamSpec {
	return nodes.ParamSpec{Name: "concurrency", Label: "Items in parallel", Type: nodes.TNumber, Default: 1, NoExpr: true,
		Description: "How many items are processed at the same time."}
}

func intParam(c nodes.Context, name string, def int) int {
	v, err := c.Number(name, 0)
	if err != nil || v <= 0 {
		return def
	}
	return int(v)
}
