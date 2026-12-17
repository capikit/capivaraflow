package llm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseCodexModels(t *testing.T) {
	out, err := os.ReadFile("testdata/codex-models.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(parseCodexModels(out), ","); got != "gpt-test-max,gpt-test-mini" {
		t.Errorf("got %q", got)
	}
	for _, bad := range []string{"", "not json", `{"models":[]}`, `[]`} {
		if l := parseCodexModels([]byte(bad)); len(l) != 0 {
			t.Errorf("%q: got %v", bad, l)
		}
	}
}

// fakeCodex writes a codex stand-in that prints the fixture catalog for
// "debug models" and counts its runs.
func fakeCodex(t *testing.T) (*Codex, string) {
	t.Helper()
	dir := t.TempDir()
	fixture, err := filepath.Abs("testdata/codex-models.json")
	if err != nil {
		t.Fatal(err)
	}
	count := filepath.Join(dir, "count")
	script := "#!/bin/sh\necho run >> '" + count + "'\n" +
		"[ \"$1 $2\" = \"debug models\" ] || exit 2\ncat '" + fixture + "'\n"
	bin := filepath.Join(dir, "codex")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return NewCodex(bin, ""), count
}

func TestCodexModels(t *testing.T) {
	c, count := fakeCodex(t)
	for i := 0; i < 2; i++ {
		l, err := c.Models(context.Background())
		if err != nil || strings.Join(l, ",") != "gpt-test-max,gpt-test-mini" {
			t.Fatalf("models %v %v", l, err)
		}
	}
	if b, _ := os.ReadFile(count); strings.Count(string(b), "run") != 1 {
		t.Errorf("the list was not cached: %d runs", strings.Count(string(b), "run"))
	}
	c.modelsAt = time.Now().Add(-codexModelsTTL - time.Second)
	if _, err := c.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(count); strings.Count(string(b), "run") != 2 {
		t.Errorf("an expired list was not read again")
	}

	missing := NewCodex(filepath.Join(t.TempDir(), "no-codex"), "")
	if l, err := missing.Models(context.Background()); err != nil || strings.Join(l, ",") != strings.Join(codexModels, ",") {
		t.Errorf("fallback %v %v", l, err)
	}
}

func TestCodexEnvDropsServerSettings(t *testing.T) {
	env := codexEnv([]string{"HOME=/h", "CAPIVARAFLOW_MASTER_KEY=x", "PATH=/bin", "CAPIVARAFLOW_DATABASE_URL=y"})
	if len(env) != 2 || env[0] != "HOME=/h" || env[1] != "PATH=/bin" {
		t.Fatalf("env = %v", env)
	}
}
