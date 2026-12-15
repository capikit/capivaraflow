package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/acme/autocert"

	"capivaraflow/internal/crypto"
)

func TestVaultCacheSealsFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "acme")
	c := vaultCache{dir: autocert.DirCache(dir), vault: crypto.TestVault()}
	ctx := context.Background()
	secret := []byte("-----BEGIN EC PRIVATE KEY-----\nnot really\n")
	if err := c.Put(ctx, "shop.example.com", secret); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "shop.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("PRIVATE KEY")) || !crypto.IsSealed(raw) {
		t.Fatal("the cached file must be sealed by the vault")
	}
	if st, _ := os.Stat(filepath.Join(dir, "shop.example.com")); st.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v, want 0600", st.Mode().Perm())
	}
	got, err := c.Get(ctx, "shop.example.com")
	if err != nil || !bytes.Equal(got, secret) {
		t.Fatalf("get: %q %v", got, err)
	}
	// A file that does not open is a miss, so the certificate is requested again.
	if err := os.WriteFile(filepath.Join(dir, "other.example.com"), []byte("plain"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, "other.example.com"); err != autocert.ErrCacheMiss {
		t.Fatalf("unreadable entry: %v", err)
	}
}
