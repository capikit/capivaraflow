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
