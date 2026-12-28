package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/config"
	"capivaraflow/internal/crypto"
	"capivaraflow/internal/store"
)

// installedServer is a folder as capi local install leaves it: the config
// file and, beside it, the environment file with what is kept out of it.
func installedServer(t *testing.T, yaml, env string) (config string) {
	t.Helper()
	dir := t.TempDir()
	config = filepath.Join(dir, "config.yaml")
	for file, text := range map[string]string{config: yaml, filepath.Join(dir, "capivaraflow.env"): env} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return config
}

// openVault opens the database at dsn, and what is sealed in it, with key.
func openVault(t *testing.T, dsn, key string) (*store.Store, *crypto.Vault) {
	t.Helper()
	st, err := store.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	raw, err := crypto.ParseKey(key, "", "key")
	if err != nil {
		t.Fatal(err)
	}
	v, err := crypto.NewVault(raw, st)
	if err != nil {
		t.Fatal(err)
	}
	return st, v
}

// The master key is changed in the database the server uses, also when only
// the environment file names it; without a database there nothing is made up.
func TestRotateMasterKey(t *testing.T) {
	ctx := context.Background()
	for _, n := range []string{"CAPIVARAFLOW_DB_DSN", "CAPIVARAFLOW_DATA_DIR"} {
		t.Setenv(n, "")
		os.Unsetenv(n)
	}
	data, elsewhere := t.TempDir(), t.TempDir()
	dsn := "file:" + filepath.Join(elsewhere, "shop.db")
	conf := installedServer(t, "data_dir: "+data+"\n", "CAPIVARAFLOW_DB_DSN="+dsn+"\n")
	old, fresh := crypto.GenerateKey(), crypto.GenerateKey()
	t.Setenv("CAPIVARAFLOW_MASTER_KEY", old)
	t.Setenv("CAPIVARAFLOW_NEW_MASTER_KEY", fresh)
	rotate := []string{"local", "rotate-master-key", "--config", conf}

	if err := capi(ctx, rotate...); err == nil || !strings.Contains(err.Error(), "no database at "+filepath.Join(elsewhere, "shop.db")) {
		t.Errorf("without a database: %v", err)
	}
	for _, d := range []string{data, elsewhere} {
		if files, _ := os.ReadDir(d); len(files) > 0 {
			t.Errorf("a database was made in %s", d)
		}
	}

	st, v := openVault(t, dsn, old)
	if out := runCLI(t, rotate...); !strings.Contains(out, "holds no secrets yet") {
		t.Errorf("a database without secrets: %q", out)
	}
	sealed, err := v.Encrypt(ctx, "w1", []byte("made-up"))
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	if out := runCLI(t, rotate...); !strings.Contains(out, "1 data keys re-wrapped in "+filepath.Join(elsewhere, "shop.db")) {
		t.Errorf("the command says %q", out)
	}
	_, v = openVault(t, dsn, fresh)
	if got, err := v.Decrypt(ctx, "w1", sealed); err != nil || string(got) != "made-up" {
		t.Errorf("with the new key: %q %v", got, err)
	}
	if err := capi(ctx, rotate...); !errors.Is(err, crypto.ErrWrongMasterKey) || !strings.Contains(err.Error(), "shop.db") {
		t.Errorf("with a key that is no longer the one: %v", err)
	}
}

// config show and the account commands see the environment file too.
func TestLocalCommandsReadTheEnvironmentFile(t *testing.T) {
	for _, n := range []string{"CAPIVARAFLOW_DB_DSN", "CAPIVARAFLOW_DATA_DIR", "CAPIVARAFLOW_PORT"} {
		t.Setenv(n, "")
		os.Unsetenv(n)
	}
	dsn := "file:" + filepath.Join(t.TempDir(), "shop.db")
	conf := installedServer(t, "port: \"8000\"\n", "CAPIVARAFLOW_PORT=9000\nCAPIVARAFLOW_DB_DSN="+dsn+"\n")
	if out := runCLI(t, "local", "config", "show", "-o", "env", "--config", conf); !strings.Contains(out, "CAPIVARAFLOW_PORT=9000\n") {
		t.Errorf("config show: %s", out)
	}
	t.Setenv("CAPIVARAFLOW_NEW_PASSWORD", "a long enough password")
	if out := runCLI(t, "local", "user", "create", "--email", "ana@example.com", "--name", "Ana", "--config", conf); !strings.Contains(out, "ana@example.com created") {
		t.Errorf("user create: %s", out)
	}
	if store.Missing("sqlite", dsn) {
		t.Error("the account is in another database")
	}
}

// config validate checks the environment file with the config file, and says
// which one is wrong.
func TestConfigValidateChecksBoth(t *testing.T) {
	conf := installedServer(t, "port: \"8000\"\nport: \"9000\"\n", "CAPIVARAFLOW_WORKERS=many\n")
	err := capi(context.Background(), "local", "config", "validate", conf)
	if err == nil || !strings.Contains(err.Error(), "1 problem(s) in "+conf) || !strings.Contains(err.Error(), "capivaraflow.env") {
		t.Errorf("got %v", err)
	}
	conf = installedServer(t, "port: \"8000\"\n", "# nothing\n")
	if out := runCLI(t, "local", "config", "validate", "--config", conf); strings.Count(out, ": ok\n") != 2 {
		t.Errorf("two files that are right: %q", out)
	}
	t.Chdir(filepath.Dir(conf))
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	if err := os.Rename(conf, "capivaraflow.yaml"); err != nil {
		t.Fatal(err)
	}
	if out := runCLI(t, "local", "config", "validate"); !strings.Contains(out, "capivaraflow.yaml: ok") {
		t.Errorf("the file it finds by itself: %q", out)
	}
	t.Chdir(t.TempDir())
	if _, err := os.Stat("/etc/capivaraflow"); errors.Is(err, fs.ErrNotExist) {
		if err := capi(context.Background(), "local", "config", "validate"); err == nil || !strings.Contains(err.Error(), "no config file found") {
			t.Errorf("without a file: %v", err)
		}
	}
}

// The service has its variables from systemd, so it starts even when its
// user cannot read the file they are in; the other commands need it.
func TestRunWithoutTheEnvironmentFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	conf := installedServer(t, "", "CAPIVARAFLOW_PORT=9000\n")
	if err := os.Chmod(filepath.Join(filepath.Dir(conf), "capivaraflow.env"), 0); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAPIVARAFLOW_CONFIG", conf)
	for name, fails := range map[string]bool{"run": false, "rotate-master-key": true} {
		root := newRoot()
		cmd, _, err := root.Find([]string{"local", name})
		if err != nil {
			t.Fatal(err)
		}
		err = root.PersistentPreRunE(cmd, nil)
		var e *config.EnvFileError
		if errors.As(err, &e) != fails {
			t.Errorf("capi local %s: %v", name, err)
		}
	}
}
