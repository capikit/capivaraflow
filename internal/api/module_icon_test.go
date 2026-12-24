package api

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/modules"
	"capivaraflow/internal/modules/modulestest"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

// A module's logo is served as a picture that may run and load nothing, and
// its translations by language.
func TestModuleIconAndTexts(t *testing.T) {
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	m := &modules.Manager{Dir: t.TempDir(), Registry: nodes.NewRegistry(), JS: script.New(time.Second)}
	modulestest.Offer(t, m, fstest.MapFS{
		"shop/module.yaml":     file("module: shop\nversion: 1.0.0\nname: Shop\nicon: icon.svg\nhosts: [shop.example.com]\nnodes:\n  - {type: ping, displayName: Ping, description: Pings the shop., request: {method: GET, url: 'https://shop.example.com'}}\n"),
		"shop/icon.svg":        file(`<svg xmlns="http://www.w3.org/2000/svg"/>`),
		"shop/locales/es.json": file(`{"Pings the shop.": "Llama a la tienda."}`),
	})
	s := &Server{Modules: m}
	r := chi.NewRouter()
	r.Use(securityHeaders)
	r.Get("/api/v1/modules/texts", s.moduleTexts)
	r.Get("/api/v1/modules/{module}/icon", s.moduleIcon)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	w := get("/api/v1/modules/shop/icon?theme=dark") // it has no dark one: the same is used
	csp := w.Header().Get("Content-Security-Policy")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "sandbox") ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(w.Body.String(), "<svg") {
		t.Errorf("icon: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := get("/api/v1/modules/none/icon"); w.Code != 404 {
		t.Errorf("a module that is not there: %d", w.Code)
	}
	if b := get("/api/v1/modules/texts?locale=es").Body.String(); !strings.Contains(b, "Llama a la tienda.") {
		t.Errorf("texts: %s", b)
	}
	if b := strings.TrimSpace(get("/api/v1/modules/texts?locale=xx").Body.String()); b != "{}" {
		t.Errorf("a language nobody has: %s", b)
	}
}
