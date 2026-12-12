// Package crypto implements the credential vault: AES-256-GCM encryption with
// a master key from the environment or a key file generated on first run.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Vault encrypts and decrypts secrets.
type Vault struct{ aead cipher.AEAD }

// NewVault builds a vault from a base64 key, or loads/creates keyFile.
func NewVault(b64Key, keyFile string) (*Vault, error) {
	var key []byte
	var err error
	switch {
	case b64Key != "":
		key, err = base64.StdEncoding.DecodeString(strings.TrimSpace(b64Key))
		if err != nil {
			return nil, fmt.Errorf("LLMFLOW_ENCRYPTION_KEY is not valid base64: %w", err)
		}
	default:
		key, err = loadOrCreateKey(keyFile)
		if err != nil {
			return nil, err
		}
	}
	if len(key) != 32 {
		return nil, errors.New("encryption key must be 32 bytes (base64-encoded)")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Vault{aead: aead}, nil
}

func loadOrCreateKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil {
		return base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		return nil, fmt.Errorf("write key file: %w", err)
	}
	return key, nil
}

// Encrypt seals plaintext; the nonce is prepended to the ciphertext.
func (v *Vault) Encrypt(plain []byte) ([]byte, error) {
	nonce := make([]byte, v.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return v.aead.Seal(nonce, nonce, plain, nil), nil
}

// Decrypt opens data produced by Encrypt.
func (v *Vault) Decrypt(data []byte) ([]byte, error) {
	ns := v.aead.NonceSize()
	if len(data) < ns {
		return nil, errors.New("ciphertext too short")
	}
	return v.aead.Open(nil, data[:ns], data[ns:], nil)
}

// EncryptJSON marshals and encrypts a value.
func (v *Vault) EncryptJSON(val any) ([]byte, error) {
	b, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
	return v.Encrypt(b)
}

// DecryptJSON decrypts and unmarshals into out.
func (v *Vault) DecryptJSON(data []byte, out any) error {
	b, err := v.Decrypt(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
