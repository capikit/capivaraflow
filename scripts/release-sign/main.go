// Command release-sign makes the key releases are signed with and signs the
// sums of a release. It runs on the release owner's machine: the private key
// is encrypted with a password and never goes to GitHub.
//
//	go run ./scripts/release-sign new              # once: the key pair
//	go run ./scripts/release-sign sign VERSION SHA256SUMS
package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"aead.dev/minisign"
	"golang.org/x/term"

	"capivaraflow/internal/update"
)

// publicKey is where the public half goes, to be built into the binary.
const publicKey = "internal/update/release.pub"

func main() {
	if err := run(os.Args[1:], ask); err != nil {
		fmt.Fprintln(os.Stderr, "release-sign:", err)
		os.Exit(1)
	}
}

func run(args []string, ask func(string) (string, error)) error {
	path := os.Getenv("CAPIVARAFLOW_RELEASE_KEY")
	if path == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		path = filepath.Join(dir, "capivaraflow", "release.key")
	}
	switch {
	case len(args) == 1 && args[0] == "new":
		return newKey(path, publicKey, ask)
	case len(args) == 3 && args[0] == "sign":
		return sign(path, args[1], args[2], ask)
	}
	return errors.New("use: release-sign new | release-sign sign VERSION SHA256SUMS")
}

func ask(label string) (string, error) {
	fmt.Fprint(os.Stderr, label+": ")
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	return string(b), err
}

func newKey(path, public string, ask func(string) (string, error)) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s exists already: servers trust the key they have, so a new one is only for a lost or stolen key (move the old file away first)", path)
	}
	password, err := ask("Password for the new key (at least 12 characters)")
	if err != nil {
		return err
	}
	if len(password) < 12 {
		return errors.New("the password is too short")
	}
	if again, err := ask("The same password again"); err != nil {
		return err
	} else if again != password {
		return errors.New("the passwords are not the same")
	}
	pub, priv, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	sealed, err := minisign.EncryptKey(password, priv)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, append(sealed, '\n'), 0o600); err != nil {
		return err
	}
	text, err := pub.MarshalText()
	if err != nil {
		return err
	}
	if err := os.WriteFile(public, append(text, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("Private key: %s (keep a copy somewhere safe, with its password)\nPublic key:  %s\n", path, public)
	return nil
}

func sign(path, version, sumsFile string, ask func(string) (string, error)) error {
	if !update.Valid(version) {
		return fmt.Errorf("%q is not a release version", version)
	}
	sums, err := os.ReadFile(sumsFile)
	if err != nil {
		return err
	}
	password, err := ask("Password of the release key")
	if err != nil {
		return err
	}
	priv, err := minisign.PrivateKeyFromFile(password, path)
	if err != nil {
		return fmt.Errorf("the key does not open: %w", err)
	}
	sig := minisign.SignWithComments(priv, sums, update.SignedAs(version), "signature of capivaraflow's "+filepath.Base(sumsFile))
	pub, ok := priv.Public().(minisign.PublicKey)
	if !ok {
		return errors.New("the key has no public half")
	}
	if err := update.VerifySums(pub, version, sums, sig); err != nil {
		return err
	}
	out := filepath.Join(filepath.Dir(sumsFile), update.SignatureFile)
	if err := os.WriteFile(out, sig, 0o644); err != nil {
		return err
	}
	fmt.Println("Signed:", out)
	return nil
}
