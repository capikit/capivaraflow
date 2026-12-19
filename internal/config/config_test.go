package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestACMEConfig(t *testing.T) {
	v := New()
	if c := Load(v); c.ACMEEnabled || c.HTTPAddr != "" || c.HTTPSAddr != "" || c.ACMEDirectory == "" {
		t.Fatalf("defaults: %+v", c)
	}
	t.Setenv("CAPIVARAFLOW_ACME_ENABLED", "true")
	t.Setenv("CAPIVARAFLOW_PUBLIC_HOST", "Flow.Example.com.")
	c := Load(New())
	if !c.ACMEEnabled || c.HTTPAddr != ":80" || c.HTTPSAddr != ":443" || c.PublicHost != "flow.example.com" {
		t.Fatalf("acme on: %+v", c)
	}
	t.Setenv("CAPIVARAFLOW_HTTPS_ADDR", ":8443")
	if c := Load(New()); c.HTTPSAddr != ":8443" || c.HTTPAddr != "" {
		t.Fatalf("an explicit listener keeps the other off: %+v", c)
	}
}

// Running ./capivaraflow from its own folder must not read the binary as config.
func TestReadFileIgnoresBinaryNamedCapivaraflow(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	os.Chdir(dir)
	os.WriteFile(filepath.Join(dir, "capivaraflow"), []byte("\x7fELF\x00\x01binary"), 0o755)
	v := New()
	if err := ReadFile(v, ""); err != nil {
		t.Fatalf("binary was read as config: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "capivaraflow.yaml"), []byte("port: \"9999\"\n"), 0o644)
	v = New()
	if err := ReadFile(v, ""); err != nil || v.GetString("port") != "9999" {
		t.Fatalf("capivaraflow.yaml not read: %v %q", err, v.GetString("port"))
	}
}

// deploy/config.example.yaml in the repository is generated; it must match the code.
func TestExampleFileIsCurrent(t *testing.T) {
	want := Example()
	got, err := os.ReadFile("../../deploy/config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("deploy/config.example.yaml is out of date: run `go run . server config example > deploy/config.example.yaml`")
	}
	if probs := Validate(want); len(probs) > 0 {
		t.Fatalf("the example does not validate: %v", probs)
	}
}

func TestValidate(t *testing.T) {
	probs := Validate([]byte("prot: 1\nport: \"8000\"\ndb:\n  driver: oracle\nworkers: many\ncode_runtimes: [{id: x}]\n"))
	if len(probs) != 3 || !probs[0].Warning || probs[0].Line != 1 || probs[1].Key != "db.driver" || probs[2].Key != "workers" {
		t.Fatalf("problems: %+v", probs)
	}
}

// outbound.allow takes only CIDR ranges, addresses and host names.
func TestValidateOutboundAllow(t *testing.T) {
	if p := Validate([]byte("outbound:\n  allow: [127.0.0.1/32, \"::1\", ollama.lan]\n  allow_private: true\n")); len(p) != 0 {
		t.Fatalf("good entries: %v", p)
	}
	if p := Validate([]byte("outbound:\n  allow: [\"http://ollama:11434\"]\n")); len(p) != 1 || !strings.Contains(p[0].Message, "outbound.allow") {
		t.Fatalf("bad entry: %v", p)
	}
}

// secure_cookies left unset is told apart from one set to false, so the
// server can treat public_host as HTTPS only in the first case.
func TestSecureCookiesSet(t *testing.T) {
	if c := Load(New()); c.SecureCookies || c.SecureCookiesSet {
		t.Fatalf("default: %+v", c)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "capivaraflow.yaml")
	if err := os.WriteFile(p, []byte("secure_cookies: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := New()
	if err := ReadFile(v, p); err != nil {
		t.Fatal(err)
	}
	if c := Load(v); c.SecureCookies || !c.SecureCookiesSet {
		t.Fatalf("false in the file: %+v", c)
	}
	t.Setenv("CAPIVARAFLOW_SECURE_COOKIES", "true")
	if c := Load(New()); !c.SecureCookies || !c.SecureCookiesSet {
		t.Fatalf("true in the environment: %+v", c)
	}
}

// Every key belongs to a section of the example file; one that does not
// would be left out of it without a word.
func TestEveryKeyHasASection(t *testing.T) {
	ex := string(Example())
	for _, k := range Keys {
		leaf := k.Name[strings.LastIndex(k.Name, ".")+1:]
		if !strings.Contains(ex, leaf+":") {
			t.Errorf("%s is not in the example file: add its section to sections", k.Name)
		}
	}
}
