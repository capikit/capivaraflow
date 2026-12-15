package runconfig

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/oci"
)

func addRegistry(t *testing.T, st *fakeStore, v interface {
	EncryptJSON(context.Context, string, any) ([]byte, error)
}, name, server, user string) {
	t.Helper()
	enc, err := v.EncryptJSON(context.Background(), "ws", map[string]any{"server": server, "username": user, "password": "tok-" + user})
	if err != nil {
		t.Fatal(err)
	}
	st.creds = append(st.creds, domain.Credential{ID: "id-" + name, WorkspaceID: "ws", Name: name, Type: RegistryType, Data: enc})
}

func TestRegistryLoginPicksByHost(t *testing.T) {
	r, st, v := setup(t)
	addRegistry(t, st, v, "hub", "", "hubuser")
	addRegistry(t, st, v, "ghcr-b", "ghcr.io", "bob")
	addRegistry(t, st, v, "ghcr-a", "https://ghcr.io", "alice")
	addRegistry(t, st, v, "local", "localhost:5000", "dev")
	ctx := context.Background()
	for _, c := range []struct{ image, name, conn, user string }{
		{"nginx:1.27", "", "hub", "hubuser"},
		{"docker.io/me/app", "", "hub", "hubuser"},
		{"ghcr.io/me/app:1", "", "ghcr-a", "alice"}, // two match: the first by name
		{"ghcr.io/me/app:1", "ghcr-b", "ghcr-b", "bob"},
		{"localhost:5000/app", "", "local", "dev"},
		{"localhost:5001/app", "", "", ""},
		{"quay.io/me/app", "", "", ""}, // no connection: anonymous
	} {
		l, err := r.RegistryLogin(ctx, "ws", c.image, c.name)
		if err != nil {
			t.Fatalf("%s: %v", c.image, err)
		}
		if l.Connection != c.conn || l.Auth.Username != c.user || (c.user != "" && l.Auth.Password != "tok-"+c.user) {
			t.Errorf("%s (%q): got %q/%q, want %q/%q", c.image, c.name, l.Connection, l.Auth.Username, c.conn, c.user)
		}
	}
	// Another workspace sees none of them.
	if l, err := r.RegistryLogin(ctx, "other", "ghcr.io/me/app", ""); err != nil || l.Connection != "" {
		t.Fatalf("other workspace: %+v %v", l, err)
	}
	// No resolver: anonymous.
	var none *Resolver
	if l, err := none.RegistryLogin(ctx, "ws", "ghcr.io/me/app", ""); err != nil || l.Connection != "" {
		t.Fatalf("nil resolver: %+v %v", l, err)
	}
}

func TestCheckRegistryRefusesWrongReferences(t *testing.T) {
	r, st, v := setup(t)
	addRegistry(t, st, v, "ghcr", "ghcr.io", "alice")
	ctx := context.Background()
	if err := r.CheckRegistry(ctx, "ws", "ghcr.io/me/app", "ghcr"); err != nil {
		t.Fatal(err)
	}
	if err := r.CheckRegistry(ctx, "ws", "ghcr.io/me/app", ""); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ image, name, want string }{
		{"ghcr.io/me/app", "missing", "no connection named"},
		{"ghcr.io/me/app", "main-db", "not a container registry login"},
		// A login is never sent to another registry.
		{"evil.example.com/me/app", "ghcr", "is a login for ghcr.io"},
		{"nginx", "ghcr", "is a login for ghcr.io"},
	} {
		err := r.CheckRegistry(ctx, "ws", c.image, c.name)
		if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s with %q: %v, want %q", c.image, c.name, err, c.want)
		}
	}
	var none *Resolver
	if err := none.CheckRegistry(ctx, "ws", "ghcr.io/me/app", "ghcr"); err == nil {
		t.Fatal("a reference needs connections")
	}
}

func TestExplainPull(t *testing.T) {
	refused := fmt.Errorf("registry ghcr.io: 401: %w", oci.ErrUnauthorized)
	if err := ExplainPull(refused, Login{Host: "ghcr.io"}); !strings.Contains(err.Error(), "add a Container registry connection for ghcr.io") || !errors.Is(err, oci.ErrUnauthorized) {
		t.Fatalf("no login: %v", err)
	}
	if err := ExplainPull(refused, Login{Host: "registry-1.docker.io"}); !strings.Contains(err.Error(), "for docker.io") {
		t.Fatalf("docker hub: %v", err)
	}
	if err := ExplainPull(refused, Login{Host: "ghcr.io", Connection: "ghcr"}); !strings.Contains(err.Error(), `check the login in the connection "ghcr"`) {
		t.Fatalf("with login: %v", err)
	}
	other := errors.New("network down")
	if ExplainPull(other, Login{Host: "ghcr.io"}) != other || ExplainPull(nil, Login{}) != nil {
		t.Fatal("other errors pass unchanged")
	}
}
