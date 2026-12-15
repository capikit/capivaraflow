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
// workspace's connections. Only they may make an application or a job read
// a connection it did not read before: a container someone controls can
// reveal any value it is given, so this is as sensitive as seeing the
// connection. Without the mark (editors, the assistant) existing
// references may be kept but none added.
func AllowSecrets(ctx context.Context) context.Context {
	return context.WithValue(ctx, secretsKey{}, true)
}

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
		if !had[n] {
			added = append(added, n)
		}
	}
	if len(added) > 0 && !secretsAllowed(ctx) {
		return domain.Invalid("secrets", fmt.Sprintf("reading the connection %s needs the permission to manage connections (an owner or admin of the workspace)",
			strings.Join(added, ", ")))
	}
	if len(after) == 0 {
		return nil
	}
	if m.Config == nil {
		return domain.Invalid("secrets", "connections are unavailable on this server")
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
