package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"llmflow/internal/config"
	"llmflow/internal/crypto"
	"llmflow/internal/store"
)

// OpenVault builds the secret vault from LLMFLOW_MASTER_KEY, checks that the
// key matches this database and, once, moves secrets sealed by the old
// single-key vault (data_dir/secret.key) into envelope encryption.
func OpenVault(ctx context.Context, cfg *config.Config, st *store.Store, log *slog.Logger) (*crypto.Vault, error) {
	master, err := crypto.MasterKeyFromEnv()
	if errors.Is(err, crypto.ErrNoMasterKey) && cfg.MasterKeyFile != "" {
		master, err = crypto.ParseKey("", cfg.MasterKeyFile, "--master-key-file")
	}
	if err != nil {
		return nil, err
	}
	// Child processes (shell and Python nodes, the Codex CLI) must never inherit the key.
	_ = os.Unsetenv(crypto.EnvMasterKey)
	_ = os.Unsetenv(crypto.EnvMasterKeyFile)
	vault, err := crypto.NewVault(master, st)
	if err != nil {
		return nil, err
	}
	if k, err := st.AnyDataKey(ctx); err != nil {
		return nil, err
	} else if k != nil {
		if err := vault.Check(k); err != nil {
			return nil, err
		}
	}
	if err := migrateLegacySecrets(ctx, cfg, st, vault, log); err != nil {
		return nil, fmt.Errorf("move secrets to the new vault: %w", err)
	}
	return vault, nil
}

// migrateLegacySecrets re-seals values written before envelope encryption.
// Their key came from LLMFLOW_ENCRYPTION_KEY or the generated secret.key file;
// that file is deleted once nothing depends on it.
func migrateLegacySecrets(ctx context.Context, cfg *config.Config, st *store.Store, vault *crypto.Vault, log *slog.Logger) error {
	secrets, err := st.Secrets(ctx)
	if err != nil {
		return err
	}
	var legacy []store.Secret
	for _, s := range secrets {
		if !crypto.IsSealed(s.Data) {
			legacy = append(legacy, s)
		}
	}
	keyFile := filepath.Join(cfg.DataDir, "secret.key")
	if len(legacy) > 0 {
		env := os.Getenv("LLMFLOW_ENCRYPTION_KEY")
		if _, statErr := os.Stat(keyFile); env == "" && statErr != nil {
			return fmt.Errorf("%d secrets use the old format, but neither %s nor LLMFLOW_ENCRYPTION_KEY is available to read them", len(legacy), keyFile)
		}
		key, err := crypto.ParseKey(env, keyFile, "the old encryption key")
		if err != nil {
			return err
		}
		for i := range legacy {
			plain, err := crypto.LegacyOpen(key, legacy[i].Data)
			if err != nil {
				return fmt.Errorf("%s %s: %w", legacy[i].Table, legacy[i].ID, err)
			}
			if legacy[i].Data, err = vault.Encrypt(ctx, legacy[i].WorkspaceID, plain); err != nil {
				return err
			}
		}
		if err := st.SaveSecrets(ctx, legacy); err != nil {
			return err
		}
		log.Info("secrets moved to envelope encryption", "count", len(legacy))
	}
	if _, err := os.Stat(keyFile); err == nil {
		if err := os.Remove(keyFile); err != nil {
			return err
		}
		log.Info("removed the old key file; the master key now comes only from "+crypto.EnvMasterKey, "file", keyFile)
	}
	return nil
}
