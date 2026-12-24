package oci

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"

	"capivaraflow/internal/netguard"
)

// ErrUnauthorized means the registry refused the pull: the image is
// private (or does not exist, which registries often answer the same way)
// and the login is missing or wrong.
var ErrUnauthorized = errors.New("the registry refused access")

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

// client reads one repository of a registry. go-containerregistry signs in
// (tokens, Basic), follows redirects, tries again what may pass and checks
// every digest.
type client struct {
	ref    Reference
	repo   name.Repository
	puller *remote.Puller
}

// newClient's connections pass the outbound guard (internal/netguard): the
// registry, its token service (the realm a registry names) and the blob
// redirects come from image references workspaces write, so a registry on
// this machine or the LAN must be opened in outbound.allow.
func newClient(ref Reference, auth Auth) (*client, error) {
	t, opts := guarded{next: registryTransport, local: local(ref.Registry)}, []name.Option(nil)
	if t.local {
		opts = append(opts, name.Insecure)
	}
	repo, err := name.NewRepository(ref.Registry+"/"+ref.Repository, opts...)
	if err != nil {
		return nil, fmt.Errorf("image %s: %w", ref.Short(), err)
	}
	login := authn.Anonymous
	if !auth.Anonymous() {
		login = &authn.Basic{Username: auth.Username, Password: auth.Password}
	}
	p, err := remote.NewPuller(remote.WithTransport(t), remote.WithAuth(login), remote.WithUserAgent("capivaraflow"))
	return &client{ref: ref, repo: repo, puller: p}, err
}

// local tells a registry on this machine, which may answer without HTTPS.
func local(registry string) bool {
	host, _, err := net.SplitHostPort(registry)
	if err != nil {
		host = registry
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// maxManifest is far above real manifests (a few KB); the library's own
// limit would let a registry fill 100 MB of memory.
const maxManifest = 4 << 20

// guarded refuses plain HTTP, except to a registry on this machine: the
// library tries it for registries on private addresses, and a login never
// travels in the clear. It also limits what a manifest may take.
type guarded struct {
	next  http.RoundTripper
	local bool
}

func (g guarded) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" && !g.local {
		return nil, fmt.Errorf("%s was asked for without HTTPS", r.URL.Host)
	}
	res, err := g.next.RoundTrip(r)
	if err == nil && strings.Contains(r.URL.Path, "/manifests/") {
		res.Body = http.MaxBytesReader(nil, res.Body, maxManifest)
	}
	return res, err
}

// explain words a registry's answer; a refusal is ErrUnauthorized.
func (c *client) explain(err error) error {
	var e *transport.Error
	if !errors.As(err, &e) {
		return fmt.Errorf("registry %s: %w", c.ref.Registry, err)
	}
	switch e.StatusCode {
	case http.StatusNotFound:
		return fmt.Errorf("image %s not found", c.ref.Short())
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("registry %s: %d %s: %w", c.ref.Registry, e.StatusCode, http.StatusText(e.StatusCode), ErrUnauthorized)
	}
	return fmt.Errorf("registry %s: %d %s", c.ref.Registry, e.StatusCode, http.StatusText(e.StatusCode))
}

// manifest fetches the image manifest for this machine's platform,
// resolving an index when the reference names one.
func (c *client) manifest(ctx context.Context) (Manifest, error) {
	var ref name.Reference = c.repo.Tag(c.ref.Tag)
	if c.ref.Digest != "" {
		ref = c.repo.Digest(c.ref.Digest)
	}
	for depth := 0; depth < 2; depth++ {
		d, err := c.puller.Get(ctx, ref)
		if err != nil {
			return Manifest{}, c.explain(err)
		}
		var m Manifest
		if err := json.Unmarshal(d.Manifest, &m); err != nil {
			return Manifest{}, fmt.Errorf("image %s: bad manifest: %w", c.ref.Short(), err)
		}
		if len(m.Manifests) == 0 {
			return m, c.valid(m.Config, m.Layers...)
		}
		next, err := pickPlatform(m.Manifests)
		if err == nil {
			err = c.valid(next)
		}
		if err != nil {
			return Manifest{}, fmt.Errorf("image %s: %w", c.ref.Short(), err)
		}
		ref = c.repo.Digest(next.Digest)
	}
	return Manifest{}, fmt.Errorf("image %s: nested indexes are not supported", c.ref.Short())
}

// valid checks the digests a manifest names, which others wrote.
func (c *client) valid(first Descriptor, more ...Descriptor) error {
	for _, d := range append([]Descriptor{first}, more...) {
		if h, err := v1.NewHash(d.Digest); err != nil || h.Algorithm != "sha256" {
			return fmt.Errorf("image %s: its manifest names a bad digest", c.ref.Short())
		}
	}
	return nil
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

// blob streams a blob, whose digest is checked as it is read.
func (c *client) blob(ctx context.Context, digest string) (io.ReadCloser, error) {
	l, err := c.puller.Layer(ctx, c.repo.Digest(digest))
	if err != nil {
		return nil, c.explain(err)
	}
	rc, err := l.Compressed()
	if err != nil {
		return nil, c.explain(err)
	}
	return rc, nil
}

var registryTransport = netguard.Transport()

// Ports are the TCP ports an image declares (EXPOSE), read from the image
// here or, without downloading it, from its registry.
func (s *Store) Ports(ctx context.Context, name string, auth Auth) ([]int, error) {
	if img, err := s.Get(name); err == nil {
		if ok, local := s.allowed(name, auth.Scope); ok {
			return exposed(img.Config), nil
		} else if local {
			return nil, fmt.Errorf("image %s: %w", name, ErrNotYours)
		}
	}
	ref, err := ParseReference(name)
	if err != nil {
		return nil, err
	}
	c, err := newClient(ref, auth)
	if err != nil {
		return nil, err
	}
	m, err := c.manifest(ctx)
	if err != nil {
		return nil, err
	}
	body, err := c.blob(ctx, m.Config.Digest)
	if err != nil {
		return nil, err
	}
	raw, err := readVerified(body, m.Config.Digest, 1<<22)
	if err != nil {
		return nil, err
	}
	var cfg ImageConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("image %s: bad configuration: %w", ref.Short(), err)
	}
	return exposed(cfg), nil
}

func exposed(cfg ImageConfig) []int { return TCPPorts(cfg.Config.ExposedPorts) }

// TCPPorts reads ports as images declare them (80/tcp, 80), in order.
func TCPPorts(declared map[string]struct{}) []int {
	var out []int
	for p := range declared {
		number, proto, _ := strings.Cut(p, "/")
		if n, err := strconv.Atoi(number); err == nil && (proto == "" || proto == "tcp") && n > 0 && n < 65536 {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}
