package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"llmflow/internal/config"
	"llmflow/internal/crypto"
	"llmflow/internal/domain"
)

// A database written by the old single-key vault is moved to envelope
// encryption on first start, and the old key file is removed.
func TestOpenVaultMigratesLegacySecrets(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfg := &config.Config{DataDir: dir, DBDriver: "sqlite",
		DBDSN: "file:" + filepath.Join(dir, "llmflow.db") + "?_pragma=foreign_keys(1)"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := OpenStore(ctx, cfg, log, true)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// What the old version left behind: secret.key plus values sealed with it.
	legacy := make([]byte, 32)
	_, _ = rand.Read(legacy)
	if err := os.WriteFile(filepath.Join(dir, "secret.key"), []byte(base64.StdEncoding.EncodeToString(legacy)), 0o600); err != nil {
		t.Fatal(err)
	}
	seal := func(b []byte) []byte {
		block, _ := aes.NewCipher(legacy)
		g, _ := cipher.NewGCM(block)
		nonce := make([]byte, g.NonceSize())
		_, _ = rand.Read(nonce)
		return g.Seal(nonce, nonce, b, nil)
	}
	data, _ := json.Marshal(map[string]any{"token": "abc"})
	cred := &domain.Credential{WorkspaceID: "ws1", Name: "c", Type: "t", Data: seal(data), CreatedBy: "u"}
	if err := st.CreateCredential(ctx, cred); err != nil {
		t.Fatal(err)
	}
	prov := &domain.LLMProvider{WorkspaceID: "ws1", Kind: "openai", Name: "p", APIKey: seal([]byte("sk-test"))}
	if err := st.CreateProvider(ctx, prov); err != nil {
		t.Fatal(err)
	}

	// No master key: refuse to start.
	t.Setenv(crypto.EnvMasterKey, "")
	if _, err := OpenVault(ctx, cfg, st, log); !errors.Is(err, crypto.ErrNoMasterKey) {
		t.Fatalf("without a master key: %v", err)
	}

	master := crypto.GenerateKey()
	t.Setenv(crypto.EnvMasterKey, master)
	v, err := OpenVault(ctx, cfg, st, log)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "secret.key")); !os.IsNotExist(err) {
		t.Fatal("old key file still present")
	}
	c, _ := st.Credential(ctx, "ws1", cred.ID)
	got := map[string]any{}
	if err := v.DecryptJSON(ctx, "ws1", c.Data, &got); err != nil || got["token"] != "abc" {
		t.Fatalf("credential after migration: %v %v", got, err)
	}
	p, _ := st.Provider(ctx, "ws1", prov.ID)
	if k, err := v.Decrypt(ctx, "ws1", p.APIKey); err != nil || string(k) != "sk-test" {
		t.Fatalf("provider key after migration: %q %v", k, err)
	}

	// The key is removed from the environment so child processes cannot see it.
	if os.Getenv(crypto.EnvMasterKey) != "" {
		t.Fatal("master key still in the environment")
	}

	// Next start: same key works, another key is refused.
	t.Setenv(crypto.EnvMasterKey, master)
	if _, err := OpenVault(ctx, cfg, st, log); err != nil {
		t.Fatal(err)
	}
	t.Setenv(crypto.EnvMasterKey, crypto.GenerateKey())
	if _, err := OpenVault(ctx, cfg, st, log); !errors.Is(err, crypto.ErrWrongMasterKey) {
		t.Fatalf("wrong master key: %v", err)
	}
}
