package infra

import (
	"context"
	"fmt"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/runconfig"
)

type secretsKey struct{}

// AllowSecrets marks ctx as coming from someone who may manage the
// workspace's secrets. Only they may make a pod, deployment or job read a
// secret it did not read before: a container someone controls can reveal
// any value it is given, so this is as sensitive as seeing the secret.
// Without the mark (editors) existing references may be kept but none
// added. The assistant asks: it adds one only when an owner or admin
// approves that very change (agent.infraWrite). Configs are not secret.
func AllowSecrets(ctx context.Context) context.Context {
	return context.WithValue(ctx, secretsKey{}, true)
}

// SecretsNeeded is the refusal of a change that makes a pod, deployment or
// job read secrets it did not read, asked without the permission. It names
// them so that whoever has the permission can be asked (the assistant
// does: see agent.infraWrite).
type SecretsNeeded struct{ Secrets []string }

func (e *SecretsNeeded) Error() string {
	return fmt.Sprintf("reading the secret %s needs the permission to manage secrets (an owner or admin of the workspace)",
		strings.Join(e.Secrets, ", "))
}

// Unwrap keeps it a validation error for the API and the CLI.
func (e *SecretsNeeded) Unwrap() error { return domain.Invalid("secrets", e.Error()) }

// SecretsAllowed reports whether ctx carries that mark.
func SecretsAllowed(ctx context.Context) bool { return secretsAllowed(ctx) }

func secretsAllowed(ctx context.Context) bool {
	ok, _ := ctx.Value(secretsKey{}).(bool)
	return ok
}

// checkSecrets refuses new references without the permission and checks
// that every reference resolves.
func (m *Manager) checkSecrets(ctx context.Context, ws string, before, after []string, c runconfig.Config) error {
	had := map[string]bool{}
	for _, n := range before {
		had[n] = true
	}
	var added []string
	for _, n := range after {
		if name, ok := strings.CutPrefix(n, "secret/"); ok && !had[n] {
			added = append(added, name)
		}
	}
	if len(added) > 0 && !secretsAllowed(ctx) {
		return &SecretsNeeded{Secrets: added}
	}
	if len(after) == 0 {
		return nil
	}
	if m.Config == nil {
		return domain.Invalid("env", "secrets and configs are unavailable on this server")
	}
	return m.Config.Check(ctx, ws, c)
}

// checkRegistry verifies an explicit registry connection: it exists, is a
// container registry login and is for the image's registry (a login is
// never sent to another registry). Empty needs no check: the pull picks
// the connection for the image's registry by itself.
func (m *Manager) checkRegistry(ctx context.Context, ws, image, name string) error {
	if name == "" {
		return nil
	}
	if m.Config == nil {
		return domain.Invalid("registry", "connections are unavailable on this server")
	}
	return m.Config.CheckRegistry(ctx, ws, image, name)
}
