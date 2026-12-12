package crypto_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"testing"

	"llmflow/internal/crypto"
)

func key(t *testing.T) []byte {
	t.Helper()
	k, err := base64.StdEncoding.DecodeString(crypto.GenerateKey())
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestEnvelopeRoundTripAndIsolation(t *testing.T) {
	ctx := context.Background()
	keys := &crypto.MemoryKeys{}
	master := key(t)
	v, _ := crypto.NewVault(master, keys)

	a, err := v.Encrypt(ctx, "ws-a", []byte("token-a"))
	if err != nil {
		t.Fatal(err)
	}
	if !crypto.IsSealed(a) {
		t.Fatal("value is not in the envelope format")
	}
	got, err := v.Decrypt(ctx, "ws-a", a)
	if err != nil || string(got) != "token-a" {
		t.Fatalf("round trip: %q %v", got, err)
	}
	if _, err := v.Decrypt(ctx, "ws-b", a); err == nil {
		t.Fatal("a secret of workspace A opened as workspace B")
	}
	b, _ := v.Encrypt(ctx, "ws-b", []byte("token-b"))
	ka, _ := keys.ActiveDataKey(ctx, "ws-a")
	kb, _ := keys.ActiveDataKey(ctx, "ws-b")
	if ka == nil || kb == nil || ka.ID == kb.ID {
		t.Fatal("each workspace must get its own data key")
	}

	// A fresh vault (new process) with the same master key opens both.
	v2, _ := crypto.NewVault(master, keys)
	if got, err := v2.Decrypt(ctx, "ws-b", b); err != nil || string(got) != "token-b" {
		t.Fatalf("reopen: %q %v", got, err)
	}

	// The wrong master key is refused clearly.
	v3, _ := crypto.NewVault(key(t), keys)
	if err := v3.Check(ka); !errors.Is(err, crypto.ErrWrongMasterKey) {
		t.Fatalf("wrong master key: %v", err)
	}
}

func TestRewrapKeepsSecretsReadable(t *testing.T) {
	ctx := context.Background()
	keys := &crypto.MemoryKeys{}
	oldKey, newKey := key(t), key(t)
	v, _ := crypto.NewVault(oldKey, keys)
	sealed, _ := v.Encrypt(ctx, "ws", []byte("secret"))

	oldC, _ := crypto.MasterCipher(oldKey)
	newC, _ := crypto.MasterCipher(newKey)
	k, _ := keys.ActiveDataKey(ctx, "ws")
	raw, err := crypto.Unwrap(oldC, k)
	if err != nil {
		t.Fatal(err)
	}
	if k.Wrapped, err = crypto.Wrap(newC, k.ID, k.WorkspaceID, raw); err != nil {
		t.Fatal(err)
	}

	v2, _ := crypto.NewVault(newKey, keys)
	if got, err := v2.Decrypt(ctx, "ws", sealed); err != nil || string(got) != "secret" {
		t.Fatalf("after rewrap: %q %v", got, err)
	}
}

func TestLegacyOpen(t *testing.T) {
	k := key(t)
	block, _ := aes.NewCipher(k)
	g, _ := cipher.NewGCM(block)
	nonce := make([]byte, g.NonceSize())
	_, _ = rand.Read(nonce)
	old := g.Seal(nonce, nonce, []byte("old"), nil)
	if crypto.IsSealed(old) {
		t.Fatal("legacy value mistaken for envelope format")
	}
	if got, err := crypto.LegacyOpen(k, old); err != nil || string(got) != "old" {
		t.Fatalf("legacy: %q %v", got, err)
	}
}

func TestParseKey(t *testing.T) {
	if _, err := crypto.ParseKey("", "", crypto.EnvMasterKey); !errors.Is(err, crypto.ErrNoMasterKey) {
		t.Fatalf("missing key: %v", err)
	}
	if _, err := crypto.ParseKey("c2hvcnQ=", "", crypto.EnvMasterKey); err == nil {
		t.Fatal("short key accepted")
	}
	if _, err := crypto.ParseKey(crypto.GenerateKey(), "", crypto.EnvMasterKey); err != nil {
		t.Fatal(err)
	}
}
