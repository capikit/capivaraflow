package modules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Official modules bring their own logo; the ones whose product has none we
// may use say so here, and show a line icon.
func TestOfficialModulesBringTheirLogo(t *testing.T) {
	none := map[string]bool{"exchange-rates": true, "monday": true, "openweather": true, "pipedrive": true}
	entries, err := os.ReadDir("../../modules")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		man, _, err := readDir(filepath.Join("../../modules", e.Name()))
		if err != nil {
			t.Errorf("%s: %v", e.Name(), err)
			continue
		}
		if isLogo(man.Icon) == none[man.Module] {
			t.Errorf("%s: icon %q", man.Module, man.Icon)
		}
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
