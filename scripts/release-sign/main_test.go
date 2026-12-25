package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aead.dev/minisign"

	"capivaraflow/internal/modules"
	"capivaraflow/internal/update"
)

func TestKeyAndSignature(t *testing.T) {
	dir := t.TempDir()
	key, pub, sums := filepath.Join(dir, "k", "release.key"), filepath.Join(dir, "release.pub"), filepath.Join(dir, "SHA256SUMS")
	say := func(answers ...string) func(string) (string, error) {
		return func(string) (string, error) { a := answers[0]; answers = answers[1:]; return a, nil }
	}
	if err := newKey(key, pub, say("short")); err == nil {
		t.Error("a short password was taken")
	}
	if err := newKey(key, pub, say("a long made-up one", "another")); err == nil {
		t.Error("two different passwords were taken")
	}
	if err := newKey(key, pub, say("a long made-up one", "a long made-up one")); err != nil {
		t.Fatal(err)
	}
	if err := newKey(key, pub, say()); err == nil || !strings.Contains(err.Error(), "exists already") {
		t.Errorf("an existing key: %v", err)
	}
	if st, _ := os.Stat(key); st.Mode().Perm() != 0o600 {
		t.Errorf("key mode %v", st.Mode())
	}
	if err := os.WriteFile(sums, []byte("abc  capi_linux_amd64\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAPIVARAFLOW_RELEASE_KEY", key)
	if err := run([]string{"sign", "v1.2.3", sums}, say("wrong password")); err == nil {
		t.Error("signed with the wrong password")
	}
	if err := run([]string{"sign", "v1.2.3", sums}, say("a long made-up one")); err != nil {
		t.Fatal(err)
	}
	k, err := minisign.PublicKeyFromFile(pub)
	if err != nil {
		t.Fatal(err)
	}
	sig, _ := os.ReadFile(filepath.Join(dir, update.SignatureFile))
	if err := update.VerifySums(k, "v1.2.3", []byte("abc  capi_linux_amd64\n"), sig); err != nil {
		t.Error(err)
	}
	if err := run([]string{"sign", "latest", sums}, say()); err == nil {
		t.Error("signed something that is not a version")
	}
	list := filepath.Join(dir, "catalog.json")
	if err := run([]string{"modules", list}, say()); err == nil {
		t.Error("signed a list that is not there")
	}
	for _, bad := range []string{"{", "{}"} {
		_ = os.WriteFile(list, []byte(bad), 0o644)
		if err := run([]string{"modules", list}, say()); err == nil {
			t.Errorf("signed %s", bad)
		}
	}
	_ = os.WriteFile(list, []byte(`{"serial":4,"modules":[{"module":"bird"}]}`), 0o644)
	if err := run([]string{"modules", list}, say("wrong password")); err == nil {
		t.Error("signed the list with the wrong password")
	}
	if err := run([]string{"modules", list}, say("a long made-up one")); err != nil {
		t.Fatal(err)
	}
	signed, _ := os.ReadFile(filepath.Join(dir, modules.CatalogFile))
	if c, err := modules.OpenCatalog(k, signed); err != nil || c.Serial != 4 {
		t.Errorf("%+v %v", c, err)
	}
	if err := run(nil, say()); err == nil {
		t.Error("no command")
	}
}

// What goes wrong is said and leaves nothing half made.
func TestWhatGoesWrong(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	gone := errors.New("no terminal")
	noAnswer := func(string) (string, error) { return "", gone }
	pass := func(string) (string, error) { return "a long made-up one", nil }
	t.Setenv("CAPIVARAFLOW_RELEASE_KEY", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	if err := run([]string{"new"}, noAnswer); !errors.Is(err, gone) {
		t.Errorf("no password: %v", err)
	}
	asked := 0
	if err := run([]string{"new"}, func(l string) (string, error) {
		if asked++; asked == 2 {
			return "", gone
		}
		return pass(l)
	}); !errors.Is(err, gone) {
		t.Errorf("no second password: %v", err)
	}
	if err := run([]string{"new"}, pass); err == nil { // no internal/update here
		t.Error("the public key was written nowhere")
	}
	if _, err := os.Stat(filepath.Join(dir, "config", "capivaraflow", "release.key")); err != nil {
		t.Errorf("the default place of the key: %v", err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := newKey(filepath.Join(file, "sub", "release.key"), file, pass); err == nil {
		t.Error("a key inside a file")
	}
	if err := sign(file, "v1.2.3", filepath.Join(dir, "missing"), nil, pass); err == nil {
		t.Error("signed sums that are not there")
	}
	if err := sign(file, "v1.2.3", file, nil, noAnswer); !errors.Is(err, gone) {
		t.Errorf("no password to sign: %v", err)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	if err := run([]string{"new"}, pass); err == nil {
		t.Error("no home folder")
	}
}

// The password comes first; then the check, which may write the sums, decides.
func TestCheckBeforeSigning(t *testing.T) {
	dir := t.TempDir()
	key, pub, sums := filepath.Join(dir, "release.key"), filepath.Join(dir, "release.pub"), filepath.Join(dir, "SHA256SUMS")
	pass := func(string) (string, error) { return "a long made-up one", nil }
	if err := newKey(key, pub, pass); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAPIVARAFLOW_RELEASE_KEY", key)
	signature := filepath.Join(dir, update.SignatureFile)
	check := func(script string) []string {
		return []string{"sign", "v1.2.3", sums, "--", "sh", "-c", script, "sh", sums}
	}
	write := `echo "abc  capi_linux_amd64" > "$1"`
	wrong := func(string) (string, error) { return "wrong password", nil }
	if err := run(check(write), wrong); err == nil {
		t.Error("signed with the wrong password")
	}
	if _, err := os.Stat(sums); err == nil {
		t.Error("the check ran before the key was open")
	}
	if err := run(check(write+"; exit 1"), pass); err == nil {
		t.Error("signed what the check refused")
	}
	if _, err := os.Stat(signature); err == nil {
		t.Error("a refused release has a signature")
	}
	if err := run(check(write), pass); err != nil {
		t.Fatal(err)
	}
	k, err := minisign.PublicKeyFromFile(pub)
	if err != nil {
		t.Fatal(err)
	}
	sig, _ := os.ReadFile(signature)
	if err := update.VerifySums(k, "v1.2.3", []byte("abc  capi_linux_amd64\n"), sig); err != nil {
		t.Error(err)
	}
	if err := run([]string{"sign", "v1.2.3", sums, "--"}, pass); err == nil {
		t.Error("an empty check was taken")
	}
}
