package update

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"

	"aead.dev/minisign"
)

// Official releases are signed: SHA256SUMS.minisig is a minisign signature of
// the release's SHA256SUMS, made with a key its owner keeps outside GitHub
// (scripts/release-sign). Whoever could change a release's files could change
// its sums too, but not sign them.

// SignatureFile is the release file with the signature of SHA256SUMS.
const SignatureFile = "SHA256SUMS.minisig"

//go:embed release.pub
var releaseKey string

// SignedAs is the comment a signature covers: it ties the sums to their
// version, so those of one release are not taken for another's.
func SignedAs(version string) string {
	return "capivaraflow v" + strings.TrimPrefix(version, "v")
}

// key is the public key releases must be signed with: the one that comes in
// this binary for the official repository, Client.Key for another one. nil
// means signatures are not asked for.
func (c *Client) key() (*minisign.PublicKey, error) {
	text := c.Key
	if text == "" && c.repo() == DefaultRepository {
		text = releaseKey
	}
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	k, err := PublicKey(text)
	if err != nil {
		return nil, err
	}
	return &k, nil
}

// PublicKey reads a minisign public key; "" is the one that comes in this
// binary, which signs the releases and the list of official modules.
func PublicKey(text string) (minisign.PublicKey, error) {
	if text = strings.TrimSpace(text); text == "" {
		text = strings.TrimSpace(releaseKey)
	}
	var k minisign.PublicKey
	if err := k.UnmarshalText([]byte(text)); err != nil {
		return k, fmt.Errorf("the public key cannot be read: %w", err)
	}
	return k, nil
}

// checkSignature downloads the signature of a release's sums and checks it.
func (c *Client) checkSignature(ctx context.Context, version string, sums []byte) error {
	k, err := c.key()
	if err != nil || k == nil {
		return err
	}
	var sig strings.Builder
	if err := c.get(ctx, c.downloadURL(version, SignatureFile), &sig, 1<<14); err != nil {
		return fmt.Errorf("release %s is not signed, so it is not installed (%w)", version, err)
	}
	return VerifySums(*k, version, sums, []byte(sig.String()))
}

// VerifySums checks the signature of a version's SHA256SUMS.
func VerifySums(k minisign.PublicKey, version string, sums, signature []byte) error {
	if !minisign.Verify(k, sums, signature) {
		return fmt.Errorf("the signature of release %s is not from capivaraflow's key; nothing was installed", version)
	}
	var s minisign.Signature
	if err := s.UnmarshalText(signature); err != nil {
		return err
	}
	if s.TrustedComment != SignedAs(version) {
		return errors.New("the signature belongs to another release (" + s.TrustedComment + "); nothing was installed")
	}
	return nil
}
