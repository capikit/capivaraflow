package jobs

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/runconfig"
)

// sources holds secrets and configs for a test.
type sources map[string]runconfig.Source

func (s sources) Source(_ context.Context, _, kind, name string) (runconfig.Source, error) {
	if src, ok := s[kind+"/"+name]; ok {
		return src, nil
	}
	return runconfig.Source{}, domain.ErrNotFound
}

// A job gets a variable from a secret and a config file; a missing key
// fails the run with a message that names no value.
func TestJobConfigAndSecrets(t *testing.T) {
	r, st := setup(t)
	ctx := context.Background()
	rc := runconfig.New(st, crypto.TestVault())
	rc.UseSources(sources{"secret/greet": {Data: map[string]string{"greeting": "hello-from-vault"}, Version: 1}})
	r.UseConfig(rc)
	j, err := st.SaveJob(ctx, domain.Job{WorkspaceID: "ws", Name: "facts", Image: "test/app:1", Command: []string{"/bin/app", "facts"},
		SecretEnv: map[string]domain.SecretRef{"GREETING": {Secret: "greet", Key: "greeting"}},
		Files:     []domain.ConfigFile{{Path: "/data/in.txt", Content: "from-config"}}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := r.Run(ctx, j, "manual", nil)
	if err != nil || run.Status != "success" {
		t.Fatalf("run: %+v %v", run, err)
	}
	if !strings.Contains(run.Output, "env=hello-from-vault") || !strings.Contains(run.Output, "in=from-config") {
		t.Fatalf("output: %q", run.Output)
	}

	j.SecretEnv["GREETING"] = domain.SecretRef{Secret: "greet", Key: "missing"}
	run, _ = r.Run(ctx, j, "manual", nil)
	if run.Status != "error" || !strings.Contains(run.Error, `no key "missing"`) || strings.Contains(run.Error, "hello-from-vault") {
		t.Fatalf("bad reference: %+v", run)
	}
}
