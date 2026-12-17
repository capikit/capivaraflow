package modules

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestOfficialModuleBrandsDrawn fails when an official module names a logo
// the interface does not carry (internal/ui/web/src/lib/brands.ts), so it
// would silently show its plain icon.
func TestOfficialModuleBrandsDrawn(t *testing.T) {
	b, err := os.ReadFile("../ui/web/src/lib/brands.ts")
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\s*([a-z0-9_]+): si[A-Z][A-Za-z0-9]*,?\s*$`).FindAllStringSubmatch(string(b), -1) {
		have[m[1]] = true
	}
	dir := "../../modules"
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	branded := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		man, _, err := readDir(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Errorf("%s: %v", e.Name(), err)
			continue
		}
		if man.Brand == "" {
			continue
		}
		branded++
		if !have[man.Brand] {
			t.Errorf("%s: brand %q has no logo in brands.ts", man.Module, man.Brand)
		}
	}
	if branded == 0 {
		t.Error("no official module has a brand")
	}
}

func TestBrandChecked(t *testing.T) {
	base := "module: demo\nversion: 1.0.0\nname: Demo\nhosts: [api.example.com]\nnodes:\n  - type: ping\n    displayName: Ping\n    description: Pings.\n    request: {method: GET, url: https://api.example.com/ping}\n"
	m, err := Parse([]byte(base + "brand: stripe\n"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Brand != "stripe" || infoOf(m).Brand != "stripe" {
		t.Errorf("brand not kept: %+v", m)
	}
	if _, err := Parse([]byte(base + "brand: \"<svg>\"\n")); err == nil || !strings.Contains(err.Error(), "brand") {
		t.Errorf("a bad brand should be refused, got %v", err)
	}
}
