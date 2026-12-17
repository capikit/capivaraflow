// Package docker is a small client for the Docker Engine API, enough for
// capivaraflow's infrastructure nodes: containers, images, networks, volumes,
// exec and logs. It talks HTTP over the daemon's unix socket (or TCP) with
// the standard library, so the binary needs no Docker SDK.
package docker

import (
	"bufio"
	"bytes"
	"capivaraflow/internal/netguard"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Labels capivaraflow puts on everything it creates, so it can tell its own
// resources apart from the rest of the host.
const (
	LabelManaged   = "io.capivaraflow.managed"
	LabelWorkspace = "io.capivaraflow.workspace"
	LabelWorkflow  = "io.capivaraflow.workflow"
)

// ErrNotFound is returned when the daemon answers 404.
var ErrNotFound = errors.New("not found")

// Client talks to one Docker daemon.
type Client struct {
	http *http.Client
	base string
	host string
}

// New connects to host: "unix:///var/run/docker.sock" (default when empty)
// or "tcp://host:2375". It is for the server's own docker_host setting; a
// host that comes from a workspace's connection uses NewGuarded.
func New(host string) (*Client, error) { return newClient(host, false) }

// NewGuarded is New for an address a workspace chose (a Docker host
// connection): a tcp:// daemon is reached through the outbound guard
// (internal/netguard), so loopback and private addresses need
// outbound.allow or outbound.allow_private.
func NewGuarded(host string) (*Client, error) { return newClient(host, true) }

func newClient(host string, guarded bool) (*Client, error) {
	if host == "" {
		host = "unix:///var/run/docker.sock"
	}
	u, err := url.Parse(host)
	if err != nil {
		return nil, fmt.Errorf("docker host %q: %w", host, err)
	}
	tr := &http.Transport{MaxIdleConns: 8, IdleConnTimeout: 60 * time.Second}
	base := "http://docker"
	switch u.Scheme {
	case "unix":
		path := u.Path
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		}
	case "tcp", "http":
		base = "http://" + u.Host
		if guarded {
			tr.DialContext = netguard.DialTimeout(15 * time.Second)
		}
	default:
		return nil, fmt.Errorf("docker host %q: use unix:// or tcp://", host)
	}
	return &Client{http: &http.Client{Transport: tr}, base: base, host: host}, nil
}

// Host is the daemon address this client uses.
func (c *Client) Host() string { return c.host }

// APIError is an error answer from the daemon.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("docker: %s (HTTP %d)", e.Message, e.Status) }

func (e *APIError) Unwrap() error {
	if e.Status == http.StatusNotFound {
		return ErrNotFound
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("docker daemon at %s: %w", c.host, err)
	}
	if res.StatusCode >= 400 {
		defer res.Body.Close()
		var e struct {
			Message string `json:"message"`
		}
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		if json.Unmarshal(raw, &e) != nil || e.Message == "" {
			e.Message = strings.TrimSpace(string(raw))
		}
		return nil, &APIError{Status: res.StatusCode, Message: e.Message}
	}
	return res, nil
}

func (c *Client) json(ctx context.Context, method, path string, query url.Values, body, out any) error {
	res, err := c.do(ctx, method, path, query, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out == nil {
		_, _ = io.Copy(io.Discard, res.Body)
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// Version describes the daemon.
type Version struct {
	Version       string `json:"Version"`
	APIVersion    string `json:"ApiVersion"`
	Os            string `json:"Os"`
	Arch          string `json:"Arch"`
	KernelVersion string `json:"KernelVersion"`
}

// Version returns the daemon version.
func (c *Client) Version(ctx context.Context) (Version, error) {
	var v Version
	return v, c.json(ctx, http.MethodGet, "/version", nil, nil, &v)
}

// Info is a subset of the daemon's system information.
type Info struct {
	Name              string `json:"Name"`
	NCPU              int    `json:"NCPU"`
	MemTotal          int64  `json:"MemTotal"`
	Containers        int    `json:"Containers"`
	ContainersRunning int    `json:"ContainersRunning"`
	Images            int    `json:"Images"`
	OperatingSystem   string `json:"OperatingSystem"`
	ServerVersion     string `json:"ServerVersion"`
}

// Info returns daemon-wide information.
func (c *Client) Info(ctx context.Context) (Info, error) {
	var i Info
	return i, c.json(ctx, http.MethodGet, "/info", nil, nil, &i)
}

func filters(labels map[string]string, extra map[string][]string) url.Values {
	f := map[string][]string{}
	for k, v := range labels {
		if v == "" {
			f["label"] = append(f["label"], k)
		} else {
			f["label"] = append(f["label"], k+"="+v)
		}
	}
	for k, v := range extra {
		f[k] = append(f[k], v...)
	}
	q := url.Values{}
	if len(f) > 0 {
		b, _ := json.Marshal(f)
		q.Set("filters", string(b))
	}
	return q
}

// demux splits Docker's multiplexed stdout/stderr stream (non-TTY
// containers) into two buffers, keeping at most limit bytes of each.
func demux(r io.Reader, stdout, stderr *bytes.Buffer, limit int) error {
	br := bufio.NewReader(r)
	hdr := make([]byte, 8)
	for {
		if _, err := io.ReadFull(br, hdr); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		n := int64(binary.BigEndian.Uint32(hdr[4:]))
		dst := stdout
		if hdr[0] == 2 {
			dst = stderr
		}
		room := int64(limit - dst.Len())
		if room < 0 {
			room = 0
		}
		if room > n {
			room = n
		}
		if _, err := io.CopyN(dst, br, room); err != nil {
			return err
		}
		if _, err := io.CopyN(io.Discard, br, n-room); err != nil {
			return err
		}
	}
}

func base64URL(b []byte) string { return base64.URLEncoding.EncodeToString(b) }
