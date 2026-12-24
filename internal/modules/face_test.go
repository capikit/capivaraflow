package modules

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

const faceManifest = `module: shop
version: 1.0.0
name: Shop
description: Orders of a shop.
icon: art/logo.svg
iconDark: art/dark.svg
hosts: [shop.example.com]
nodes:
  - type: orders
    displayName: List orders
    description: The latest orders.
    params: [{name: day, label: Day, type: string}]
    request: {method: GET, url: https://shop.example.com/orders}
`

const drawing = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#336699" d="M0 0h24v24z"/></svg>`

func faceArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A module installed from elsewhere shows its own logo and speaks the
// person's language with nothing of it known to capivaraflow.
func TestModuleBringsItsLogoAndTexts(t *testing.T) {
	reg := nodes.NewRegistry()
	m := &Manager{Dir: t.TempDir(), Registry: reg, JS: script.New(time.Second)}
	files := map[string]string{
		"module.yaml": faceManifest, "art/logo.svg": drawing, "art/dark.svg": strings.Replace(drawing, "336699", "99ccff", 1),
		"locales/pt-BR.json": `{"List orders": "Listar pedidos", "Day": "Dia", "Remove": "Aceitar", "The latest orders.": " "}`,
	}
	info, err := m.InstallArchive(faceArchive(t, files), "", "test")
	if err != nil {
		t.Fatal(err)
	}
	var d nodes.Descriptor
	for _, x := range reg.List() {
		d = x
	}
	if !strings.HasPrefix(d.Logo, "/api/v1/modules/shop/icon?theme=light&v=") || !strings.Contains(d.LogoDark, "theme=dark") || d.Icon != "puzzle" || info.Logo != d.Logo {
		t.Fatalf("logo not shown: %+v, %+v", d, info)
	}
	if string(m.Logo("shop", false)) != drawing || !strings.Contains(string(m.Logo("shop", true)), "99ccff") || m.Logo("other", false) != nil {
		t.Error("the wrong drawing is served")
	}
	got := m.Texts("pt-BR")
	if len(got) != 2 || got["List orders"] != "Listar pedidos" || got["Day"] != "Dia" {
		t.Errorf("only its own texts, with a translation, are kept: %v", got)
	}
	if len(m.Texts("es")) != 0 {
		t.Error("no Spanish was given")
	}

	for name, change := range map[string]map[string]string{
		"a missing logo":        {"art/logo.svg": ""},
		"a logo that is a page": {"art/logo.svg": "<html></html>"},
		"broken translations":   {"locales/es.json": `["x"]`},
		"a very long text":      {"locales/es.json": `{"Day": "` + strings.Repeat("a", maxTextLength+1) + `"}`},
	} {
		bad := map[string]string{}
		for k, v := range files {
			bad[k] = v
		}
		for k, v := range change {
			if v == "" {
				delete(bad, k)
			} else {
				bad[k] = v
			}
		}
		if _, err := m.InstallArchive(faceArchive(t, bad), "", "test"); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestIconIsAPlainDrawing(t *testing.T) {
	wrap := func(s string) string { return `<svg xmlns="http://www.w3.org/2000/svg">` + s + `</svg>` }
	for _, ok := range []string{drawing, wrap(`<defs><linearGradient id="g"/></defs><path fill="url(#g)"/><use href="#g"/>`), wrap(`<style>.a{fill:#fff}</style>`)} {
		if err := checkSVG([]byte(ok)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "text", `<!DOCTYPE svg><svg/>`, "<svg><path></svg>",
		wrap(`<script>1</script>`), wrap(`<foreignObject/>`), wrap(`<path onclick="1"/>`), wrap(`<a href="#x"/>`),
		wrap(`<use href="https://example.com/x.svg#a"/>`), wrap(`<image href="data:image/png;base64,AA"/>`),
		wrap(`<path fill="url(https://example.com/x)"/>`), wrap(`<path style="fill: URL( 'https://example.com/x' )"/>`),
		wrap(`<style>@import "https://example.com/x.css";</style>`), wrap(`<style>a{b:\75rl(x)}</style>`),
		wrap(strings.Repeat("<path/>", maxLogo/7)),
	} {
		if checkSVG([]byte(bad)) == nil {
			t.Errorf("accepted: %.80s", bad)
		}
	}
	for _, name := range []string{"../x.svg", "/x.svg", "a//b.svg"} {
		if _, err := Parse([]byte(strings.Replace(faceManifest, "art/logo.svg", name, 1))); err == nil {
			t.Errorf("icon %s was accepted", name)
		}
	}
	if _, err := Parse([]byte(strings.Replace(faceManifest, "art/dark.svg", "dark.png", 1))); err == nil {
		t.Error("a dark icon that is not an SVG was accepted")
	}
}
