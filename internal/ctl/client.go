// Package ctl is `capi ctl`, the command-line client of an capivaraflow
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
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Settings is what `capi ctl login` saves.
type Settings struct {
	Server    string `yaml:"server"`
	Token     string `yaml:"token"`
	Workspace string `yaml:"workspace"`
	// Insecure skips TLS certificate checks (self-signed test servers only).
	Insecure bool `yaml:"insecure,omitempty"`
	// From is the file the login was read from (not saved).
	From string `yaml:"-"`
}

// serverFiles are where an capivaraflow server on this machine writes its
// ctl.yaml (ctl_file): with CAPIVARAFLOW_DATA_DIR, the default ./data, and the
// folder install.sh uses. Like kubectl on a k3s node, capi ctl uses it
// when there is no login of your own.
func serverFiles() []string {
	var out []string
	if d := os.Getenv("CAPIVARAFLOW_DATA_DIR"); d != "" {
		out = append(out, filepath.Join(d, "ctl.yaml"))
	}
	return append(out, filepath.Join("data", "ctl.yaml"), "/opt/capivaraflow/data/ctl.yaml")
}

// SettingsFile is where the login is kept (readable by its owner only).
func SettingsFile() (string, error) {
	if f := os.Getenv("CAPIVARAFLOW_CTL_CONFIG"); f != "" {
		return f, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "capivaraflow", "ctl.yaml"), nil
}

// Load reads the saved login, then lets CAPIVARAFLOW_SERVER, CAPIVARAFLOW_TOKEN and
// CAPIVARAFLOW_WORKSPACE override it (for CI and scripts).
func Load() (Settings, error) {
	var s Settings
	if f, err := SettingsFile(); err == nil {
		if data, err := os.ReadFile(f); err == nil {
			if err := yaml.Unmarshal(data, &s); err != nil {
				return s, fmt.Errorf("%s: %w", f, err)
			}
			s.From = f
		}
	}
	var denied string
	if s.Token == "" && os.Getenv("CAPIVARAFLOW_CTL_CONFIG") == "" && os.Getenv("CAPIVARAFLOW_TOKEN") == "" {
		for _, f := range serverFiles() {
			data, err := os.ReadFile(f)
			if errors.Is(err, fs.ErrPermission) && denied == "" {
				denied = f
			}
			if err != nil {
				continue
			}
			var srv Settings
			if yaml.Unmarshal(data, &srv) == nil && srv.Token != "" {
				s, s.From = srv, f
				break
			}
		}
	}
	if v := os.Getenv("CAPIVARAFLOW_SERVER"); v != "" {
		s.Server = v
	}
	if v := os.Getenv("CAPIVARAFLOW_TOKEN"); v != "" {
		s.Token = v
	}
	if v := os.Getenv("CAPIVARAFLOW_WORKSPACE"); v != "" {
		s.Workspace = v
	}
	if s.Server == "" || s.Token == "" {
		if denied != "" {
			return s, fmt.Errorf("not logged in, and this server's %s is readable only by its user: run capi ctl login URL, or sudo capi ctl ...", denied)
		}
		return s, errors.New("not logged in: run capi ctl login URL (it opens the browser), or set CAPIVARAFLOW_SERVER and CAPIVARAFLOW_TOKEN")
	}
	return s, nil
}

// Save writes the login with owner-only permissions.
func Save(s Settings) (string, error) {
	f, err := SettingsFile()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return "", err
	}
	data, err := yaml.Marshal(s)
	if err != nil {
		return "", err
	}
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return "", err
	}
	return f, os.Rename(tmp, f)
}

// Client calls the REST API.
type Client struct {
	Settings
	http *http.Client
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
	Status  int
	Code    string
	Message string
	Body    []byte
}

func (e *APIError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "the server refused the token: run capi ctl login again"
	case http.StatusForbidden:
		return "not allowed: " + e.Message
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("the server answered %d", e.Status)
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
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach %s: %w", c.Server, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusUnprocessableEntity {
		ae := &APIError{Status: resp.StatusCode, Body: data}
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil {
			ae.Code, ae.Message = e.Error.Code, e.Error.Message
		}
		return ae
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
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach %s: %w", c.Server, err)
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		ae := &APIError{Status: resp.StatusCode, Body: data}
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil {
			ae.Code, ae.Message = e.Error.Code, e.Error.Message
		}
		return nil, ae
	}
	return resp, nil
}

// NewInProcess builds a client whose requests never leave the process: rt
// serves them (the server's own router, which knows who they act as).
func NewInProcess(workspace string, rt http.RoundTripper) *Client {
	return &Client{Settings: Settings{Server: "http://capivaraflow.internal", Workspace: workspace}, http: &http.Client{Transport: rt}}
}
