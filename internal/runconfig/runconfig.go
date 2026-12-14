// Package runconfig turns the configuration of an application or a job
// (variables from connections, files) into what its containers get. It is
// the only place that reads connection values for containers: right before
// a container starts, from the vault, so no value is ever stored with the
// application or job, returned by the API or written to the audit log.
package runconfig

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"llmflow/internal/container"
	"llmflow/internal/domain"
)

// Store is what the resolver needs from persistence.
type Store interface {
	ListCredentials(ctx context.Context, workspaceID string) ([]domain.Credential, error)
	Credential(ctx context.Context, workspaceID, id string) (domain.Credential, error)
}

// Vault decrypts connection data.
type Vault interface {
	DecryptJSON(ctx context.Context, ws string, data []byte, out any) error
}

// Resolver reads the connections that applications and jobs reference.
type Resolver struct {
	store Store
	vault Vault
}

// New builds a resolver.
func New(st Store, v Vault) *Resolver { return &Resolver{store: st, vault: v} }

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

// find looks connections up by name; a missing or ambiguous name is an
// error that says how to fix it.
func (r *Resolver) find(ctx context.Context, ws string, names []string) (map[string]domain.Credential, error) {
	if len(names) == 0 {
		return nil, nil
	}
	if r == nil {
		return nil, fmt.Errorf("connections are unavailable on this server")
	}
	list, err := r.store.ListCredentials(ctx, ws)
	if err != nil {
		return nil, fmt.Errorf("list connections: %w", err)
	}
	byName := map[string][]domain.Credential{}
	for _, c := range list {
		byName[c.Name] = append(byName[c.Name], c)
	}
	out := map[string]domain.Credential{}
	for _, n := range names {
		switch found := byName[n]; len(found) {
		case 0:
			return nil, domain.Invalid("secret", fmt.Sprintf("no connection named %q in this workspace", n))
		case 1:
			out[n] = found[0]
		default:
			return nil, domain.Invalid("secret", fmt.Sprintf("%d connections are named %q; rename all but one", len(found), n))
		}
	}
	return out, nil
}

// Digest fingerprints the configuration and the versions of the
// connections it reads (their ids and change times, never their values).
// It changes when a referenced connection is edited, which rolls the
// application, the way a changed pod template does.
func (r *Resolver) Digest(ctx context.Context, ws string, c Config) (string, error) {
	creds, err := r.find(ctx, ws, c.names())
	if err != nil {
		return "", err
	}
	versions := map[string]string{}
	for n, cr := range creds {
		versions[n] = cr.ID + "@" + strconv.FormatInt(cr.UpdatedAt.UnixNano(), 10)
	}
	return domain.ConfigDigest(c.SecretEnv, c.Files, versions), nil
}

// values decrypts the fields of the referenced connections.
func (r *Resolver) values(ctx context.Context, ws string, c Config) (map[string]map[string]any, error) {
	creds, err := r.find(ctx, ws, c.names())
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	for n, meta := range creds {
		full, err := r.store.Credential(ctx, ws, meta.ID)
		if err != nil {
			return nil, fmt.Errorf("connection %q: %w", n, err)
		}
		data := map[string]any{}
		if err := r.vault.DecryptJSON(ctx, full.WorkspaceID, full.Data, &data); err != nil {
			return nil, fmt.Errorf("connection %q cannot be decrypted", n)
		}
		out[n] = data
	}
	return out, nil
}

func field(vals map[string]map[string]any, ref domain.SecretRef) (string, error) {
	v, ok := vals[ref.Secret][ref.Key]
	if !ok {
		return "", domain.Invalid("secret", fmt.Sprintf("connection %q has no field %q", ref.Secret, ref.Key))
	}
	switch x := v.(type) {
	case string:
		return x, nil
	case nil:
		return "", nil
	case bool:
		return strconv.FormatBool(x), nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	}
	b, _ := json.Marshal(v)
	return string(b), nil
}

// Check verifies that every reference resolves: the connections exist and
// have the fields. Saving calls it, so a typo shows at once rather than
// when a container fails to start.
func (r *Resolver) Check(ctx context.Context, ws string, c Config) error {
	if len(c.names()) == 0 {
		return nil
	}
	vals, err := r.values(ctx, ws, c)
	if err != nil {
		return err
	}
	for _, ref := range c.SecretEnv {
		if _, err := field(vals, ref); err != nil {
			return err
		}
	}
	for _, f := range c.Files {
		if f.IsSecret() {
			if _, err := field(vals, domain.SecretRef{Secret: f.Secret, Key: f.Key}); err != nil {
				return err
			}
		}
	}
	return nil
}

// Apply adds the configuration to a container spec: the variables from
// connections (on a copy of the spec's environment, so the caller's map
// never holds a value) and the files with their modes. r may be nil when
// the configuration reads no connection.
func Apply(ctx context.Context, r *Resolver, ws string, c Config, s *container.Spec) error {
	if len(c.SecretEnv) == 0 && len(c.Files) == 0 {
		return nil
	}
	var vals map[string]map[string]any
	if len(c.names()) > 0 {
		var err error
		if vals, err = r.values(ctx, ws, c); err != nil {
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
		if f.IsSecret() {
			v, err := field(vals, domain.SecretRef{Secret: f.Secret, Key: f.Key})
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
