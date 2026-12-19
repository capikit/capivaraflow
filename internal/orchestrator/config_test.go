package orchestrator

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/runconfig"
)

// secretSource is one secret whose value and version a test changes.
type secretSource struct {
	mu  sync.Mutex
	src runconfig.Source
}

func (s *secretSource) Source(_ context.Context, ws, kind, name string) (runconfig.Source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ws != "ws" || kind != "secret" || name != "api" {
		return runconfig.Source{}, domain.ErrNotFound
	}
	return s.src, nil
}

func (s *secretSource) set(v string, version int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.src = runconfig.Source{Data: map[string]string{"token": v}, Version: version}
}

// An application reads a secret's key as a file; editing the secret
// rolls it, and the new replicas see the new value. The value
// never reaches the stored definition or the replicas' labels.
func TestSecretChangeRollsApplication(t *testing.T) {
	MinReady = 500 * time.Millisecond
	t.Cleanup(func() { MinReady = 5 * time.Second })
	o, eng, st := setup(t)
	ctx := context.Background()
	resolver := runconfig.New(st, crypto.TestVault())
	secrets := &secretSource{}
	secrets.set("first-value", 1)
	resolver.UseSources(secrets)
	o.UseConfig(resolver)

	svc := domain.Service{WorkspaceID: "ws", ProjectID: "p", Name: "web", Image: "test/app:1", Replicas: 1,
		Command:   []string{"/bin/app", "serve", "8080"},
		SecretEnv: map[string]domain.SecretRef{"TOKEN": {Secret: "api", Key: "token"}},
		Files: []domain.ConfigFile{{Path: "token", Secret: "api", Key: "token"},
			{Path: "/etc/web.conf", Content: "mode=test"}}}
	applied, _, err := o.Apply(ctx, svc)
	if err != nil {
		t.Fatal(err)
	}
	first := waitOneReady(t, o, applied)
	if got := run(t, eng, first, "cat", "/run/secrets/token", "/etc/web.conf"); !strings.Contains(got, "/run/secrets/token: first-value") || !strings.Contains(got, "mode=test") {
		t.Fatalf("files in the replica: %q", got)
	}
	if got := run(t, eng, first, "ls", "/run/secrets/token"); !strings.Contains(got, "-r--------") {
		t.Fatalf("secret file mode: %q", got)
	}

	time.Sleep(10 * time.Millisecond) // a later change time
	secrets.set("second-value", 2)
	o.Kick()
	var second string
	waitFor(t, "the rolling update after the secret changed", func() bool {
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
