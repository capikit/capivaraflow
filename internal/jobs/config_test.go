package jobs

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/crypto"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/runconfig"
)

// A job gets a variable from a connection and a config file; a missing
// field fails the run with a message that names no value.
func TestJobConfigAndSecrets(t *testing.T) {
	r, st := setup(t)
	ctx := context.Background()
	vault := crypto.TestVault()
	r.UseConfig(runconfig.New(st, vault))
	enc, _ := vault.EncryptJSON(ctx, "ws", map[string]any{"greeting": "hello-from-vault"})
	if err := st.CreateCredential(ctx, &domain.Credential{WorkspaceID: "ws", Name: "greet", Type: "x", Data: enc}); err != nil {
		t.Fatal(err)
	}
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
	if run.Status != "error" || !strings.Contains(run.Error, `no field "missing"`) || strings.Contains(run.Error, "hello-from-vault") {
		t.Fatalf("bad reference: %+v", run)
	}
}
