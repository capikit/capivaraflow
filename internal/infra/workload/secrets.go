package workload

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/runconfig"
)

type secretsKey struct{}

// allowed are the secrets a change may hand over: every one, or only those
// named, and why not the others.
type allowed struct {
	all  bool
	only []string
	why  string
}

// AllowSecrets marks ctx as coming from someone who may manage the
// workspace's secrets. Only they may make a container or job read a
// secret it did not read before: a container someone controls can reveal
// any value it is given, so this is as sensitive as seeing the secret.
// Without the mark (editors) existing references may be kept but none
// added. The assistant asks: it adds one only when an owner or admin
// approves that very change (agent.infraWrite). Configs are not secret.
func AllowSecrets(ctx context.Context) context.Context {
	return context.WithValue(ctx, secretsKey{}, allowed{all: true})
}

// AllowOnlySecrets is AllowSecrets for the secrets named and no other: the
// files a workflow applies come from whoever writes them, so the person who
// published it says which secrets they may hand over. why is the refusal of
// the others, with %s where their names go.
func AllowOnlySecrets(ctx context.Context, names []string, why string) context.Context {
	return context.WithValue(ctx, secretsKey{}, allowed{only: names, why: why})
}

type ownSecretKey struct{}

// AllowSecret marks ctx as allowed to read one secret: the one just made
// for the container that reads it, whose value nobody had.
func AllowSecret(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, ownSecretKey{}, name)
}

// SecretsNeeded is the refusal of a change that makes a container or
// job read secrets it did not read, asked without the permission. It names
// them so that whoever has the permission can be asked (the assistant
// does: see agent.infraWrite).
type SecretsNeeded struct {
	Secrets []string
	Why     string // the refusal, with %s where their names go; empty: the permission lacks
}

func (e *SecretsNeeded) Error() string {
	why := e.Why
	if why == "" {
		why = "reading the secret %s needs the permission to manage secrets (an owner or admin of the workspace)"
	}
	return fmt.Sprintf(why, strings.Join(e.Secrets, ", "))
}

// Unwrap keeps it a validation error for the API and the CLI.
func (e *SecretsNeeded) Unwrap() error { return domain.Invalid("secrets", e.Error()) }

// SecretsAllowed reports whether ctx may hand over every secret.
func SecretsAllowed(ctx context.Context) bool {
	a, _ := ctx.Value(secretsKey{}).(allowed)
	return a.all
}

// NeedSecrets refuses the secrets that ctx may not hand over: nil when it
// may hand over all of these.
func NeedSecrets(ctx context.Context, names ...string) error {
	a, _ := ctx.Value(secretsKey{}).(allowed)
	if a.all {
		return nil
	}
	if left := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return slices.Contains(a.only, n) }); len(left) > 0 {
		return &SecretsNeeded{Secrets: left, Why: a.why}
	}
	return nil
}

// checkSecrets refuses new references without the permission and checks
// that every reference resolves.
func (m *Desk) checkSecrets(ctx context.Context, ws string, before, after []string, c runconfig.Config) error {
	had := map[string]bool{}
	for _, n := range before {
		had[n] = true
	}
	var added []string
	for _, n := range after {
		if name, ok := strings.CutPrefix(n, "secret/"); ok && !had[n] && name != ctx.Value(ownSecretKey{}) {
			added = append(added, name)
		}
	}
	if err := NeedSecrets(ctx, added...); err != nil {
		return err
	}
	if len(after) == 0 {
		return nil
	}
	if m.refs == nil {
		return domain.Invalid("env", "secrets and configs are unavailable on this server")
	}
	return m.refs.Check(ctx, ws, c)
}

func (m *Desk) checkRegistry(ctx context.Context, ws, image, name string) error {
	return runconfig.CheckRegistry(ctx, m.refs, ws, image, name)
}
