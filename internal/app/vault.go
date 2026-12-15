package app

import (
	"context"
	"errors"
	"log/slog"
	"os"

	"capivaraflow/internal/config"
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/store"
)

// OpenVault builds the secret vault from CAPIVARAFLOW_MASTER_KEY, checks that the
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
	return vault, nil
}
