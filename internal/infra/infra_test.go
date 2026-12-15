package infra

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/runconfig"
	"capivaraflow/internal/store"
)

func setup(t *testing.T) (*Manager, *store.Store) {
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &Manager{Store: st}, st
}

// A restart is not in the file, so applying the exported file after one
// must not count as a change (nor restart every copy again).
func TestApplyAfterRestartIsUnchanged(t *testing.T) {
	m, st := setup(t)
	ctx := context.Background()
	now := time.Now().UTC()
	if _, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: "ws", Name: "web", Image: "nginx", Replicas: 1, Restart: "always", Network: "private", RestartedAt: &now}); err != nil {
		t.Fatal(err)
	}
	file, err := m.Export(ctx, "ws", "application", "web")
	if err != nil {
		t.Fatal(err)
	}
	if res, err := m.Apply(ctx, "ws", "u", file, true); err != nil || res.Action != "unchanged" {
		t.Fatalf("apply the export after a restart: %+v %v", res, err)
	}
}

// An explicit registry connection is checked when saving, kept in the file
// and recorded as in use, so it cannot be deleted from under the job.
func TestJobRegistryReference(t *testing.T) {
	m, st := setup(t)
	ctx := context.Background()
	vault := crypto.TestVault()
	m.Config = runconfig.New(st, vault)
	for _, c := range []struct{ name, typ, server string }{{"ghcr", runconfig.RegistryType, "ghcr.io"}, {"db", "postgres", ""}} {
		enc, _ := vault.EncryptJSON(ctx, "ws", map[string]any{"server": c.server, "username": "u", "password": "p"})
		if err := st.CreateCredential(ctx, &domain.Credential{WorkspaceID: "ws", Name: c.name, Type: c.typ, Data: enc}); err != nil {
			t.Fatal(err)
		}
	}
	for file, want := range map[string]string{
		"job: a\nimage: ghcr.io/me/a\nregistry: missing\n": "no connection named",
		"job: a\nimage: ghcr.io/me/a\nregistry: db\n":      "not a container registry login",
		"job: a\nimage: quay.io/me/a\nregistry: ghcr\n":    "is a login for ghcr.io",
	} {
		for _, dry := range []bool{true, false} {
			if _, err := m.Apply(ctx, "ws", "u", []byte(file), dry); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("%q (dry run %v): %v, want %q", file, dry, err, want)
			}
		}
	}
	file := []byte("job: a\nimage: ghcr.io/me/a\nregistry: ghcr\n")
	if res, err := m.Apply(ctx, "ws", "u", file, false); err != nil || res.Action != "created" {
		t.Fatalf("apply: %+v %v", res, err)
	}
	if uses, _ := st.CredentialUses(ctx, "ws", "ghcr"); len(uses) != 1 || uses[0].Name != "a" {
		t.Fatalf("references: %+v", uses)
	}
	if out, err := m.Export(ctx, "ws", "job", "a"); err != nil || !strings.Contains(string(out), "registry: ghcr\n") {
		t.Fatalf("export: %s %v", out, err)
	}
	if res, err := m.Apply(ctx, "ws", "u", []byte("job: a\nimage: ghcr.io/me/a\n"), false); err != nil || res.Action != "updated" {
		t.Fatalf("drop the registry: %+v %v", res, err)
	}
	if uses, _ := st.CredentialUses(ctx, "ws", "ghcr"); len(uses) != 0 {
		t.Fatalf("references after dropping it: %+v", uses)
	}
}

func TestApplyIsIdempotent(t *testing.T) {
	m, st := setup(t)
	ctx := context.Background()
	job := []byte("job: render\nimage: alpine\nschedule: \"0 * * * *\"\n")
	for i, want := range []string{"created", "unchanged"} {
		res, err := m.Apply(ctx, "ws", "u", job, false)
		if err != nil || res.Action != want {
			t.Fatalf("apply %d: %+v %v", i, res, err)
		}
	}
	res, err := m.Apply(ctx, "ws", "u", []byte("job: render\nimage: alpine:3\n"), true)
	if err != nil || res.Action != "updated" || !res.DryRun {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	if j, _ := st.Job(ctx, "ws", "render"); j.Image != "alpine" {
		t.Fatalf("a dry run changed the job: %+v", j)
	}

	route := []byte("route: web\nhost: web.example.com\npath: /web\nto: { application: web, port: 80 }\n")
	if _, err := m.Apply(ctx, "ws", "u", route, false); err == nil {
		t.Fatal("a route to a missing application should fail")
	}
	if _, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: "ws", Name: "web", Image: "nginx", Replicas: 1, Restart: "always", Network: "private"}); err != nil {
		t.Fatal(err)
	}
	if res, err := m.Apply(ctx, "ws", "u", route, false); err != nil || res.Action != "created" {
		t.Fatalf("route: %+v %v", res, err)
	}
	if out, err := m.Export(ctx, "ws", "route", "web"); err != nil || !strings.HasPrefix(string(out), "route: web\n") {
		t.Fatalf("export: %s %v", out, err)
	}
	if _, err := m.Apply(ctx, "ws", "u", []byte("application: x\nimage: y\n"), false); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("without containers: %v", err)
	}
}
