package app

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/caddyserver/certmagic"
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

func TestSealedStorage(t *testing.T) {
	dir, ctx := t.TempDir(), context.Background()
	s := sealedStorage{&certmagic.FileStorage{Path: dir}, crypto.TestVault()}
	secret := []byte("a certificate's key")
	if err := s.Store(ctx, "certificates/ca/shop.key", secret); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "certificates", "ca", "shop.key")
	raw, err := os.ReadFile(file)
	if err != nil || bytes.Contains(raw, secret) || !crypto.IsSealed(raw) {
		t.Fatalf("the file must be sealed by the vault (%v)", err)
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v, want 0600", st.Mode().Perm())
	}
	if st, _ := os.Stat(filepath.Dir(file)); st.Mode().Perm() != 0o700 {
		t.Fatalf("folder mode %v, want 0700", st.Mode().Perm())
	}
	if got, err := s.Load(ctx, "certificates/ca/shop.key"); err != nil || !bytes.Equal(got, secret) {
		t.Fatalf("load: %q %v", got, err)
	}
	if !s.Exists(ctx, "certificates/ca/shop.key") || !s.Exists(ctx, "certificates/ca") || s.Exists(ctx, "certificates/none") {
		t.Fatal("exists")
	}
	// A file that does not open is missing, so the certificate is requested again.
	if err := os.WriteFile(file, []byte("plain"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(ctx, "certificates/ca/shop.key"); !errors.Is(err, fs.ErrNotExist) || s.Exists(ctx, "certificates/ca/shop.key") {
		t.Fatalf("unreadable entry: %v", err)
	}
}
