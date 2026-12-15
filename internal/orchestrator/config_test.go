package orchestrator

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/runconfig"
)

// An application reads a connection field as a secret file; editing the
// connection rolls it, and the new replicas see the new value. The value
// never reaches the stored definition or the replicas' labels.
func TestSecretChangeRollsApplication(t *testing.T) {
	MinReady = 500 * time.Millisecond
	t.Cleanup(func() { MinReady = 5 * time.Second })
	o, eng, st := setup(t)
	ctx := context.Background()
	vault := crypto.TestVault()
	o.UseConfig(runconfig.New(st, vault))

	enc, _ := vault.EncryptJSON(ctx, "ws", map[string]any{"token": "first-value"})
	cred := &domain.Credential{WorkspaceID: "ws", Name: "api", Type: "x", Data: enc}
	if err := st.CreateCredential(ctx, cred); err != nil {
		t.Fatal(err)
	}
	svc := domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "web", Image: "test/app:1", Replicas: 1,
		Command:   []string{"/bin/app", "serve", "8080"},
		SecretEnv: map[string]domain.SecretRef{"TOKEN": {Secret: "api", Key: "token"}},
		Files: []domain.ConfigFile{{Path: "token", Secret: "api", Key: "token"},
			{Path: "/etc/web.conf", Content: "mode=test"}}}
	applied, _, err := o.Apply(ctx, svc)
	if err != nil {
		t.Fatal(err)
	}
	if uses, _ := st.CredentialUses(ctx, "ws", "api"); len(uses) != 1 || uses[0].Name != "web" {
		t.Fatalf("references: %+v", uses)
	}
	first := waitOneReady(t, o, applied)
	if got := run(t, eng, first, "cat", "/run/secrets/token", "/etc/web.conf"); !strings.Contains(got, "/run/secrets/token: first-value") || !strings.Contains(got, "mode=test") {
		t.Fatalf("files in the replica: %q", got)
	}
	if got := run(t, eng, first, "ls", "/run/secrets/token"); !strings.Contains(got, "-r--------") {
		t.Fatalf("secret file mode: %q", got)
	}

	time.Sleep(10 * time.Millisecond) // a later change time
	enc, _ = vault.EncryptJSON(ctx, "ws", map[string]any{"token": "second-value"})
	cred.Data = enc
	if err := st.UpdateCredential(ctx, *cred); err != nil {
		t.Fatal(err)
	}
	o.Kick()
	var second string
	waitFor(t, "the rolling update after the connection changed", func() bool {
		s := o.Status(applied)
		if len(s.Replicas) != 1 || s.Replicas[0].ID == first || !s.Replicas[0].Ready || !s.Replicas[0].Current {
			return false
		}
		second = s.Replicas[0].ID
		return true
	})
	if got := run(t, eng, second, "cat", "/run/secrets/token"); !strings.Contains(got, "second-value") {
		t.Fatalf("after the update: %q", got)
	}

	stored, _ := st.Service(ctx, "ws", "web")
	info, _ := eng.Inspect(ctx, second)
	for _, where := range []string{strings.Join(mapValues(stored.Env), " "), strings.Join(mapValues(info.Labels), " ")} {
		if strings.Contains(where, "value") {
			t.Fatalf("a secret value leaked: %s", where)
		}
	}
}

func mapValues(m map[string]string) []string {
	var out []string
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func waitOneReady(t *testing.T, o *Orchestrator, svc domain.Service) string {
	t.Helper()
	var id string
	waitFor(t, "a ready replica", func() bool {
		s := o.Status(svc)
		if s.Ready != 1 || len(s.Replicas) != 1 {
			return false
		}
		id = s.Replicas[0].ID
		return true
	})
	return id
}

func run(t *testing.T, eng *container.Native, id string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if code, err := eng.Exec(ctx, id, container.ExecSpec{Cmd: append([]string{"/bin/app"}, args...), Stdout: &out}); err != nil || code != 0 {
		t.Fatalf("exec: %d %v", code, err)
	}
	return out.String()
}
