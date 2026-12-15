package runconfig

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/oci"
)

// RegistryType is the connection type that holds a container registry
// login (fields server, username, password).
const RegistryType = "dockerRegistry"

// Login is what an image is pulled with: the login of the workspace's
// registry connection for the image's registry, or none (anonymous).
type Login struct {
	Auth       container.Auth
	Connection string // the connection's name; "" pulls anonymously
	Host       string // the image's registry (registry-1.docker.io for Docker Hub)
}

// RegistryLogin picks the login to pull image with in a workspace. An
// explicit connection name (an application's or job's registry field) must
// be a registry connection for the image's registry. Without one, the
// workspace's registry connections whose server is the image's registry
// are used, the first by name when several match; none pulls anonymously.
// A login is only ever sent to the registry its connection names. r may be
// nil (no connections on this server): images are then pulled anonymously.
func (r *Resolver) RegistryLogin(ctx context.Context, ws, image, name string) (Login, error) {
	// The scope tells the image store who asks: an image that is already
	// on the server is only used by workspaces that may have it.
	l := Login{Host: oci.RegistryHost(image), Auth: container.Auth{Scope: ws}}
	if l.Host == "" {
		return l, nil // the pull reports the bad name
	}
	if r == nil {
		if name != "" {
			return l, fmt.Errorf("connections are unavailable on this server")
		}
		return l, nil
	}
	list, err := r.store.ListCredentials(ctx, ws)
	if err != nil {
		return l, fmt.Errorf("list connections: %w", err)
	}
	var regs []domain.Credential
	for _, c := range list {
		if name != "" && c.Name != name {
			continue
		}
		if c.Type == RegistryType || name != "" {
			regs = append(regs, c)
		}
	}
	if name != "" {
		switch {
		case len(regs) == 0:
			return l, domain.Invalid("registry", fmt.Sprintf("no connection named %q in this workspace", name))
		case len(regs) > 1:
			return l, domain.Invalid("registry", fmt.Sprintf("%d connections are named %q; rename all but one", len(regs), name))
		case regs[0].Type != RegistryType:
			return l, domain.Invalid("registry", fmt.Sprintf("connection %q is not a container registry login", name))
		}
	}
	sort.SliceStable(regs, func(i, j int) bool { return regs[i].Name < regs[j].Name })
	for _, c := range regs {
		data, err := r.decrypt(ctx, ws, c)
		if err != nil {
			return l, err
		}
		server, _ := data["server"].(string)
		if !oci.SameRegistry(server, image) {
			if name != "" {
				return l, domain.Invalid("registry", fmt.Sprintf("connection %q is a login for %s, but the image comes from %s",
					name, oci.NormalizeRegistry(server), l.Host))
			}
			continue
		}
		user, _ := data["username"].(string)
		pass, _ := data["password"].(string)
		l.Auth, l.Connection = container.Auth{Username: user, Password: pass, Scope: ws}, c.Name
		return l, nil
	}
	return l, nil
}

// CheckRegistry verifies an application's or job's explicit registry
// connection: it exists, is a registry login and is for the image's
// registry. Saving calls it, like Check.
func (r *Resolver) CheckRegistry(ctx context.Context, ws, image, name string) error {
	if name == "" {
		return nil
	}
	_, err := r.RegistryLogin(ctx, ws, image, name)
	return err
}

func (r *Resolver) decrypt(ctx context.Context, ws string, meta domain.Credential) (map[string]any, error) {
	full, err := r.store.Credential(ctx, ws, meta.ID)
	if err != nil {
		return nil, fmt.Errorf("connection %q: %w", meta.Name, err)
	}
	data := map[string]any{}
	if err := r.vault.DecryptJSON(ctx, full.WorkspaceID, full.Data, &data); err != nil {
		return nil, fmt.Errorf("connection %q cannot be decrypted", meta.Name)
	}
	return data, nil
}

// BuildLogins gives an image build of a workspace the logins of its base
// images (container.BuildRequest.Auth) and explains a pull they refused.
type BuildLogins struct {
	ctx  context.Context
	r    *Resolver
	ws   string
	mu   sync.Mutex
	last Login
}

// BuildLogins starts the logins of one build in workspace ws.
func (r *Resolver) BuildLogins(ctx context.Context, ws string) *BuildLogins {
	return &BuildLogins{ctx: ctx, r: r, ws: ws}
}

// Auth is the login for a base image: the workspace's registry connection
// for its registry, or none. A connection that cannot be read pulls
// anonymously; the registry then says whether that is enough.
func (b *BuildLogins) Auth(image string) container.Auth {
	l, err := b.r.RegistryLogin(b.ctx, b.ws, image, "")
	if err != nil {
		l = Login{Host: oci.RegistryHost(image), Auth: container.Auth{Scope: b.ws}}
	}
	b.mu.Lock()
	b.last = l
	b.mu.Unlock()
	return l.Auth
}

// Explain adds what to do to a build that failed because a registry
// refused a base image (the last one pulled).
func (b *BuildLogins) Explain(err error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return ExplainPull(err, b.last)
}

// ExplainPull adds what to do to a pull the registry refused: add a
// registry connection for its host, or fix the login that was used.
func ExplainPull(err error, l Login) error {
	if errors.Is(err, oci.ErrNotYours) {
		return fmt.Errorf("%w; images a workspace builds are only its own to use", err)
	}
	if err == nil || !errors.Is(err, oci.ErrUnauthorized) {
		return err
	}
	if l.Connection != "" {
		return fmt.Errorf("%w; check the login in the connection %q (and that it may read this image)", err, l.Connection)
	}
	host := l.Host
	if host == "registry-1.docker.io" {
		host = "docker.io"
	}
	return fmt.Errorf("%w; if the image is private, add a Container registry connection for %s to this workspace", err, host)
}
