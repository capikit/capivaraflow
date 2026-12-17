package oci

import (
	"capivaraflow/internal/netguard"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
)

// Media types the registry client understands.
const (
	mtOCIIndex      = "application/vnd.oci.image.index.v1+json"
	mtOCIManifest   = "application/vnd.oci.image.manifest.v1+json"
	mtDockerList    = "application/vnd.docker.distribution.manifest.list.v2+json"
	mtDockerV2      = "application/vnd.docker.distribution.manifest.v2+json"
	maxManifestSize = 4 << 20
)

// ErrUnauthorized means the registry refused the pull: the image is
// private (or does not exist, which registries often answer the same way)
// and the login is missing or wrong.
var ErrUnauthorized = errors.New("the registry refused access")

// denied wraps a 401 or 403 answer so callers can tell it with errors.Is.
func denied(registry, status string) error {
	return fmt.Errorf("registry %s: %s: %w", registry, status, ErrUnauthorized)
}

func refused(code int) bool {
	return code == http.StatusUnauthorized || code == http.StatusForbidden
}

// Auth is a registry login (from a connection). Empty means anonymous.
type Auth struct {
	Username string
	Password string
	// Scope is who asks (a workspace's id); never sent anywhere. The image
	// store uses it to remember who may use an image it already has (see
	// access.go). Empty is the server itself: public images only.
	Scope string
}

// Anonymous tells whether no login is given.
func (a Auth) Anonymous() bool { return a.Username == "" && a.Password == "" }

// Descriptor points at a blob.
type Descriptor struct {
	MediaType string    `json:"mediaType"`
	Digest    string    `json:"digest"`
	Size      int64     `json:"size"`
	Platform  *Platform `json:"platform,omitempty"`
}

// Platform of an image in an index.
type Platform struct {
	Architecture string `json:"architecture"`
	OS           string `json:"os"`
	Variant      string `json:"variant,omitempty"`
}

// Manifest is an image manifest or an index (Manifests set).
type Manifest struct {
	SchemaVersion int          `json:"schemaVersion"`
	MediaType     string       `json:"mediaType"`
	Config        Descriptor   `json:"config"`
	Layers        []Descriptor `json:"layers"`
	Manifests     []Descriptor `json:"manifests"`
}

// ImageConfig is the part of the image configuration the runtime uses.
type ImageConfig struct {
	Architecture string `json:"architecture"`
	OS           string `json:"os"`
	Config       struct {
		User         string              `json:"User"`
		Env          []string            `json:"Env"`
		Entrypoint   []string            `json:"Entrypoint"`
		Cmd          []string            `json:"Cmd"`
		WorkingDir   string              `json:"WorkingDir"`
		ExposedPorts map[string]struct{} `json:"ExposedPorts"`
		Labels       map[string]string   `json:"Labels"`
		StopSignal   string              `json:"StopSignal"`
	} `json:"config"`
	RootFS struct {
		Type    string   `json:"type"`
		DiffIDs []string `json:"diff_ids"`
	} `json:"rootfs"`
}

// client talks to one registry repository with token or basic auth.
type client struct {
	http  *http.Client
	ref   Reference
	auth  Auth
	mu    sync.Mutex
	token string
	basic bool
}

// newClient's connections pass the outbound guard (internal/netguard): the
// registry, its token service (the realm a registry names) and the blob
// redirects come from image references workspaces write, so a registry on
// this machine or the LAN must be opened in outbound.allow.
func newClient(ref Reference, auth Auth) *client {
	return &client{http: &http.Client{Timeout: 0, Transport: registryTransport}, ref: ref, auth: auth}
}

func (c *client) base() string {
	scheme := "https"
	if strings.HasPrefix(c.ref.Registry, "localhost") || strings.HasPrefix(c.ref.Registry, "127.0.0.1") {
		scheme = "http"
	}
	return scheme + "://" + c.ref.Registry + "/v2/" + c.ref.Repository
}

// do sends a request, answering a 401 challenge once.
func (c *client) do(ctx context.Context, method, u string, accept []string) (*http.Response, error) {
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, u, nil)
		if err != nil {
			return nil, err
		}
		for _, a := range accept {
			req.Header.Add("Accept", a)
		}
		req.Header.Set("User-Agent", "capivaraflow")
		c.mu.Lock()
		switch {
		case c.token != "":
			req.Header.Set("Authorization", "Bearer "+c.token)
		case c.basic:
			req.SetBasicAuth(c.auth.Username, c.auth.Password)
		}
		c.mu.Unlock()
		res, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode != http.StatusUnauthorized || attempt == 1 {
			return res, nil
		}
		challenge := res.Header.Get("WWW-Authenticate")
		res.Body.Close()
		if err := c.login(ctx, challenge); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("unreachable")
}

// login answers a WWW-Authenticate challenge (Bearer token or Basic).
func (c *client) login(ctx context.Context, challenge string) error {
	scheme, params := parseChallenge(challenge)
	switch strings.ToLower(scheme) {
	case "basic":
		if c.auth.Username == "" {
			return fmt.Errorf("registry %s needs a login: %w", c.ref.Registry, ErrUnauthorized)
		}
		c.mu.Lock()
		c.basic = true
		c.mu.Unlock()
		return nil
	case "bearer":
	default:
		return fmt.Errorf("registry %s: unsupported authentication %q", c.ref.Registry, scheme)
	}
	realm := params["realm"]
	if realm == "" {
		return fmt.Errorf("registry %s: token challenge without realm", c.ref.Registry)
	}
	q := url.Values{}
	if s := params["service"]; s != "" {
		q.Set("service", s)
	}
	scope := params["scope"]
	if scope == "" {
		scope = "repository:" + c.ref.Repository + ":pull"
	}
	q.Set("scope", scope)
	u, err := url.Parse(realm)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("registry %s: bad token realm", c.ref.Registry)
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	if c.auth.Username != "" {
		req.SetBasicAuth(c.auth.Username, c.auth.Password)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if refused(res.StatusCode) {
		return fmt.Errorf("registry %s: login failed (%s): %w", c.ref.Registry, res.Status, ErrUnauthorized)
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("registry %s: login failed (%s)", c.ref.Registry, res.Status)
	}
	var tok struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&tok); err != nil {
		return fmt.Errorf("registry %s: bad token answer: %w", c.ref.Registry, err)
	}
	c.mu.Lock()
	c.token = tok.Token
	if c.token == "" {
		c.token = tok.AccessToken
	}
	c.mu.Unlock()
	return nil
}

func parseChallenge(h string) (string, map[string]string) {
	scheme, rest, _ := strings.Cut(strings.TrimSpace(h), " ")
	params := map[string]string{}
	for rest != "" {
		rest = strings.TrimLeft(rest, " ,")
		k, v, ok := strings.Cut(rest, "=")
		if !ok {
			break
		}
		if strings.HasPrefix(v, `"`) {
			end := strings.Index(v[1:], `"`)
			if end < 0 {
				break
			}
			params[strings.ToLower(k)] = v[1 : end+1]
			rest = v[end+2:]
		} else {
			val, after, _ := strings.Cut(v, ",")
			params[strings.ToLower(k)] = val
			rest = after
		}
	}
	return scheme, params
}

// manifest fetches the image manifest for this machine's platform,
// resolving an index when the reference names one.
func (c *client) manifest(ctx context.Context) (Manifest, string, error) {
	accept := []string{mtOCIManifest, mtDockerV2, mtOCIIndex, mtDockerList}
	ref := c.ref.ref()
	for depth := 0; depth < 2; depth++ {
		res, err := c.do(ctx, http.MethodGet, c.base()+"/manifests/"+ref, accept)
		if err != nil {
			return Manifest{}, "", err
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, maxManifestSize))
		res.Body.Close()
		if err != nil {
			return Manifest{}, "", err
		}
		if res.StatusCode == http.StatusNotFound {
			return Manifest{}, "", fmt.Errorf("image %s not found", c.ref.Short())
		}
		if refused(res.StatusCode) {
			return Manifest{}, "", denied(c.ref.Registry, res.Status)
		}
		if res.StatusCode != http.StatusOK {
			return Manifest{}, "", fmt.Errorf("registry %s: %s", c.ref.Registry, res.Status)
		}
		sum := sha256.Sum256(body)
		digest := "sha256:" + hex.EncodeToString(sum[:])
		if strings.HasPrefix(ref, "sha256:") && ref != digest {
			return Manifest{}, "", fmt.Errorf("image %s: manifest digest mismatch", c.ref.Short())
		}
		var m Manifest
		if err := json.Unmarshal(body, &m); err != nil {
			return Manifest{}, "", fmt.Errorf("image %s: bad manifest: %w", c.ref.Short(), err)
		}
		if m.MediaType == "" {
			m.MediaType = res.Header.Get("Content-Type")
		}
		if len(m.Manifests) == 0 {
			return m, digest, nil
		}
		d, err := pickPlatform(m.Manifests)
		if err != nil {
			return Manifest{}, "", fmt.Errorf("image %s: %w", c.ref.Short(), err)
		}
		ref = d.Digest
	}
	return Manifest{}, "", fmt.Errorf("image %s: nested indexes are not supported", c.ref.Short())
}

// pickPlatform chooses the linux image for this CPU.
func pickPlatform(ds []Descriptor) (Descriptor, error) {
	arch, variant := runtime.GOARCH, ""
	if arch == "arm" {
		variant = "v7"
	}
	if arch == "arm64" {
		variant = "v8"
	}
	var fallback *Descriptor
	for i, d := range ds {
		p := d.Platform
		if p == nil || p.OS != "linux" || p.Architecture != arch {
			continue
		}
		if variant == "" || p.Variant == variant {
			return d, nil
		}
		if fallback == nil {
			fallback = &ds[i]
		}
	}
	if fallback != nil {
		return *fallback, nil
	}
	return Descriptor{}, fmt.Errorf("no image for linux/%s", arch)
}

// blob streams a blob; the caller checks the digest.
func (c *client) blob(ctx context.Context, digest string) (io.ReadCloser, error) {
	res, err := c.do(ctx, http.MethodGet, c.base()+"/blobs/"+digest, nil)
	if err != nil {
		return nil, err
	}
	if refused(res.StatusCode) {
		res.Body.Close()
		return nil, denied(c.ref.Registry, res.Status)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("registry %s: blob %s: %s", c.ref.Registry, digest[:19], res.Status)
	}
	return res.Body, nil
}

var registryTransport = netguard.Transport()
