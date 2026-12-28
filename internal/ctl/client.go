// Package ctl is `capi`, the command-line client of an capivaraflow
// server. It talks only to the REST API, with an API key, so it works from
// any machine and needs nothing from the server's own files.
package ctl

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Settings is one server to talk to: what `capi login` saves as a context,
// and what a server writes to its data_dir/ctl.yaml.
type Settings struct {
	Server    string `yaml:"server"`
	Token     string `yaml:"token"`
	Workspace string `yaml:"workspace"`
	// WorkspaceName is the workspace's name, when it is known (not saved here).
	WorkspaceName string `yaml:"-"`
	// Insecure skips TLS certificate checks (self-signed test servers only).
	Insecure bool `yaml:"insecure,omitempty"`
	// From is the file the login was read from (not saved).
	From string `yaml:"-"`
	// Context is the name of the saved context it came from (not saved
	// here: ctl.yaml keeps it as the context's name).
	Context string `yaml:"-"`
	// asked is the workspace a command or the environment named, until the
	// server says which one it is.
	asked string
}

// Client calls the REST API.
type Client struct {
	Settings
	// LastVersion is the server's version, from its last answer (empty
	// when it did not say: an older server, or a request not signed in).
	LastVersion string
	http        *http.Client
	// emptyList is the last list of the workspace that came back with
	// nothing in it.
	emptyList string
}

// NewClient builds a client for the settings.
func NewClient(s Settings) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(s.Server, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("server must be a URL such as https://capivaraflow.example.com, got %q", s.Server)
	}
	s.Server = u.String()
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if s.Insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // asked for with --insecure
	}
	return &Client{Settings: s, http: &http.Client{Transport: tr, Timeout: 2 * time.Minute,
		// Never send the token to another host on a redirect.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Host != via[0].URL.Host {
				return errors.New("the server redirected to another host; use its final address with --server")
			}
			return nil
		}}}, nil
}

// APIError is an error answer from the server.
type APIError struct {
	Status   int
	Code     string
	Message  string
	Resource string // the one refused (kind/name), of several sent together
	Body     []byte
}

func (e *APIError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "the server refused the token: run capi login again"
	case http.StatusForbidden:
		return "not allowed: " + e.Message
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("the server answered %d", e.Status)
}

// apiError reads an error answer.
func apiError(status int, body []byte) *APIError {
	var e struct {
		Error struct {
			Code     string `json:"code"`
			Message  string `json:"message"`
			Resource string `json:"resource"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e) // a body that is something else says nothing more
	return &APIError{Status: status, Code: e.Error.Code, Message: e.Error.Message, Resource: e.Error.Resource, Body: body}
}

// Do sends a request to /api/v1+path. A non-nil in is sent as JSON unless it
// is a []byte (sent as YAML). out receives the JSON answer.
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	ctype := ""
	switch v := in.(type) {
	case nil:
	case []byte:
		body, ctype = bytes.NewReader(v), "application/yaml"
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		body, ctype = bytes.NewReader(b), "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Server+"/api/v1"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("User-Agent", "capivaraflow-ctl")
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	c.announce(method, path)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach %s: %w", c.Server, err)
	}
	defer resp.Body.Close()
	c.LastVersion = resp.Header.Get(VersionHeader)
	warnVersion(c.LastVersion)
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	if method == "GET" && strings.HasPrefix(path, c.ws("")+"/") && itemsIn(data) == 0 {
		c.emptyList = strings.TrimPrefix(path, c.ws(""))
	}
	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusUnprocessableEntity {
		return apiError(resp.StatusCode, data)
	}
	switch o := out.(type) {
	case nil:
		return nil
	case *[]byte:
		*o = data
		return nil
	default:
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("unexpected answer from the server: %w", err)
		}
		if resp.StatusCode == http.StatusUnprocessableEntity {
			return errUnprocessable
		}
		return nil
	}
}

var errUnprocessable = errors.New("the server could not use the file")

// ws prefixes a path with the current workspace.
func (c *Client) ws(path string) string {
	return "/workspaces/" + url.PathEscape(c.Workspace) + path
}

// Stream sends a request whose answer may take long (a build) and returns
// the open answer. The caller closes it.
func (c *Client) Stream(ctx context.Context, method, path string, body io.Reader, ctype string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.Server+"/api/v1"+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("User-Agent", "capivaraflow-ctl")
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	hc := *c.http
	hc.Timeout = 0
	c.announce(method, path)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach %s: %w", c.Server, err)
	}
	c.LastVersion = resp.Header.Get(VersionHeader)
	warnVersion(c.LastVersion)
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, apiError(resp.StatusCode, data)
	}
	return resp, nil
}

// NewInProcess builds a client whose requests never leave the process: rt
// serves them (the server's own router, which knows who they act as).
func NewInProcess(workspace string, rt http.RoundTripper) *Client {
	return &Client{Settings: Settings{Server: "http://capivaraflow.internal", Workspace: workspace}, http: &http.Client{Transport: rt}}
}
