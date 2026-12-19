// Package runconfig turns the configuration of a pod, deployment or job
// (variables and files from secrets and configs) into what its containers
// get. It is the only place that reads those values for containers: right
// before a container starts, so no value is ever stored with the workload,
// returned by the API or written to the audit log. It also picks the
// registry login (a connection) an image is pulled with.
package runconfig

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

// Store is what the resolver needs from persistence: the connections,
// for registry logins.
type Store interface {
	ListCredentials(ctx context.Context, workspaceID string) ([]domain.Credential, error)
	Credential(ctx context.Context, workspaceID, id string) (domain.Credential, error)
}

// Vault decrypts connection data.
type Vault interface {
	DecryptJSON(ctx context.Context, ws string, data []byte, out any) error
}

// Source is the content of a secret or config: its keys and values, and a
// version that changes whenever they do.
type Source struct {
	Data    map[string]string
	Version int
}

// Sources reads secrets and configs ("secret" or "config", and the name);
// a missing one is domain.ErrNotFound.
type Sources interface {
	Source(ctx context.Context, ws, kind, name string) (Source, error)
}

// Resolver reads what pods, deployments and jobs reference.
type Resolver struct {
	store Store
	vault Vault
	src   Sources
}

// New builds a resolver.
func New(st Store, v Vault) *Resolver { return &Resolver{store: st, vault: v} }

// UseSources sets where secrets and configs are read.
func (r *Resolver) UseSources(src Sources) { r.src = src }

// Config is the part of an application or job this package resolves.
type Config struct {
	SecretEnv map[string]domain.SecretRef
	Files     []domain.ConfigFile
}

// Of returns the configuration of an application.
func Of(s domain.Service) Config { return Config{s.SecretEnv, s.Files} }

// OfJob returns the configuration of a job.
func OfJob(j domain.Job) Config { return Config{j.SecretEnv, j.Files} }

func (c Config) names() []string {
	return domain.Job{SecretEnv: c.SecretEnv, Files: c.Files}.Secrets()
}

// sources reads the secrets and configs the configuration names
// ("secret/db"); a missing one is an error that says which.
func (r *Resolver) sources(ctx context.Context, ws string, names []string) (map[string]Source, error) {
	if len(names) == 0 {
		return nil, nil
	}
	if r == nil || r.src == nil {
		return nil, fmt.Errorf("secrets and configs are unavailable on this server")
	}
	out := map[string]Source{}
	for _, n := range names {
		kind, name, _ := strings.Cut(n, "/")
		src, err := r.src.Source(ctx, ws, kind, name)
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.Invalid("env", fmt.Sprintf("there is no %s named %q in this workspace", kind, name))
		}
		if err != nil {
			return nil, err
		}
		out[n] = src
	}
	return out, nil
}

// Digest fingerprints the configuration and the versions of the secrets
// and configs it reads (never their values). It changes when one of them
// is edited, which rolls the pods, the way a changed pod template does.
func (r *Resolver) Digest(ctx context.Context, ws string, c Config) (string, error) {
	srcs, err := r.sources(ctx, ws, c.names())
	if err != nil {
		return "", err
	}
	versions := map[string]string{}
	for n, s := range srcs {
		versions[n] = strconv.Itoa(s.Version)
	}
	return domain.ConfigDigest(c.SecretEnv, c.Files, versions), nil
}

func field(srcs map[string]Source, ref domain.SecretRef) (string, error) {
	src := ref.Source()
	v, ok := srcs[src].Data[ref.Key]
	if !ok {
		kind, name, _ := strings.Cut(src, "/")
		return "", domain.Invalid("env", fmt.Sprintf("%s %q has no key %q", kind, name, ref.Key))
	}
	return v, nil
}

// Check verifies that every reference resolves: the connections exist and
// have the fields. Saving calls it, so a typo shows at once rather than
// when a container fails to start.
func (r *Resolver) Check(ctx context.Context, ws string, c Config) error {
	if len(c.names()) == 0 {
		return nil
	}
	vals, err := r.sources(ctx, ws, c.names())
	if err != nil {
		return err
	}
	for _, ref := range c.SecretEnv {
		if _, err := field(vals, ref); err != nil {
			return err
		}
	}
	for _, f := range c.Files {
		if f.FromKey() {
			if _, err := field(vals, f.Ref()); err != nil {
				return err
			}
		}
	}
	return nil
}

// Apply adds the configuration to a container spec: the variables from
// secrets and configs (on a copy of the spec's environment, so the
// caller's map never holds a value) and the files with their modes. r may
// be nil when the configuration reads neither.
func Apply(ctx context.Context, r *Resolver, ws string, c Config, s *container.Spec) error {
	if len(c.SecretEnv) == 0 && len(c.Files) == 0 {
		return nil
	}
	var vals map[string]Source
	if names := c.names(); len(names) > 0 {
		var err error
		if vals, err = r.sources(ctx, ws, names); err != nil {
			return err
		}
	}
	env := make(map[string]string, len(s.Env)+len(c.SecretEnv))
	for k, v := range s.Env {
		env[k] = v
	}
	for name, ref := range c.SecretEnv {
		v, err := field(vals, ref)
		if err != nil {
			return err
		}
		env[name] = v
	}
	s.Env = env
	files := make(map[string][]byte, len(s.Files)+len(c.Files))
	for k, v := range s.Files {
		files[k] = v
	}
	modes := make(map[string]uint32, len(s.FileModes)+len(c.Files))
	for k, v := range s.FileModes {
		modes[k] = v
	}
	for _, f := range c.Files {
		body := []byte(f.Content)
		if f.FromKey() {
			v, err := field(vals, f.Ref())
			if err != nil {
				return err
			}
			body = []byte(v)
		}
		files[f.Path], modes[f.Path] = body, f.FileMode()
	}
	s.Files, s.FileModes = files, modes
	return nil
}
