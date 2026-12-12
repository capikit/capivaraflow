package config

import (
	"os"
	"path/filepath"
	"testing"
)

// Running ./llmflow from its own folder must not read the binary as config.
func TestReadFileIgnoresBinaryNamedLlmflow(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	os.Chdir(dir)
	os.WriteFile(filepath.Join(dir, "llmflow"), []byte("\x7fELF\x00\x01binary"), 0o755)
	v := New()
	if err := ReadFile(v, ""); err != nil {
		t.Fatalf("binary was read as config: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "llmflow.yaml"), []byte("port: \"9999\"\n"), 0o644)
	v = New()
	if err := ReadFile(v, ""); err != nil || v.GetString("port") != "9999" {
		t.Fatalf("llmflow.yaml not read: %v %q", err, v.GetString("port"))
	}
}

// llmflow.example.yaml in the repository is generated; it must match the code.
func TestExampleFileIsCurrent(t *testing.T) {
	want := Example()
	got, err := os.ReadFile("../../llmflow.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("llmflow.example.yaml is out of date: run `go run . config example > llmflow.example.yaml`")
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
