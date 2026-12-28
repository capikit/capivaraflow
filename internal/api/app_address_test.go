package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

type webManifest struct {
	ID    string `json:"id"`
	Start string `json:"start_url"`
	Scope string `json:"scope"`
	Name  string `json:"name"`
	Short string `json:"short_name"`
	Color string `json:"background_color"`
	Icons []struct{ Src, Sizes, Type string }
}

// An app on the home screen of a phone opens itself, under its own name:
// at its address in capivaraflow, at a domain and at a path of one.
func TestAppOnAHomeScreen(t *testing.T) {
	s := newAppServer(t)
	a := s.app(domain.AppPublic)
	read := func(s *appServer, who string, a domain.App) (int, webManifest, string) {
		t.Helper()
		code, raw := s.do(who, "GET", "/apps/"+a.ID+"/manifest.webmanifest", nil)
		var m webManifest
		if code == http.StatusOK {
			if err := json.Unmarshal([]byte(raw), &m); err != nil {
				t.Fatalf("%v: %s", err, raw)
			}
		}
		return code, m, raw
	}
	is := func(s *appServer, start string) {
		t.Helper()
		code, m, raw := read(s, "", a)
		if code != http.StatusOK || m.Start != start || m.Scope != start || m.ID != start || m.Name != "Harbor Coffee" || m.Short != "Harbor Coffee" {
			t.Errorf("at %q: %d %s, want it to open %s", s.host, code, raw, start)
		}
		if len(m.Icons) != 3 || m.Icons[0].Src != s.base+"/icon-192.png" || m.Color != "#17181c" {
			t.Errorf("an app without an icon of its own has the product's: %s", raw)
		}
	}
	is(s, "/apps/"+a.ID)
	is(s.domain("harbor.example.com", "app/harbor-coffee"), "/")
	is(s.domain("example.com", "{/shop: app/harbor-coffee}"), "/shop")
	is(s, "/apps/"+a.ID)

	// The name of an app is for who may open it.
	a.Access = domain.AppInternal
	s.ok("PUT", "/apps/"+a.ID, a, nil)
	if code, _, raw := read(s, "", a); code != http.StatusUnauthorized || strings.Contains(raw, "Harbor") {
		t.Errorf("a visitor of an app for members: %d %s", code, raw)
	}
	if code, m, raw := read(s, s.member, a); code != http.StatusOK || m.Name != "Harbor Coffee" {
		t.Errorf("a member: %d %s", code, raw)
	}
	a.Access = domain.AppRestricted
	s.ok("PUT", "/apps/"+a.ID, a, nil)
	var link struct{ Key string }
	s.ok("POST", "/apps/"+a.ID+"/links", map[string]any{"label": "Ana Lima"}, &link)
	if code, _, raw := read(s, "", a); code != http.StatusForbidden || strings.Contains(raw, "Harbor") {
		t.Errorf("without the personal link: %d %s", code, raw)
	}
	if code, m, raw := read(s, appLinkCookie(a.ID)+"="+link.Key, a); code != http.StatusOK || m.Start != "/apps/"+a.ID || strings.Contains(raw, link.Key) {
		t.Errorf("with the personal link: %d %s", code, raw)
	}
}

// The icon of an app is the picture its author chose, when a phone takes it.
func TestAppIcon(t *testing.T) {
	s := newAppServer(t)
	upload := func(w, h int) string {
		t.Helper()
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
			t.Fatal(err)
		}
		it, err := s.api.Media.Add(t.Context(), s.ws, s.admin.ID, "sign.png", &b)
		if err != nil {
			t.Fatal(err)
		}
		return it.URL
	}
	square, wide := upload(512, 512), upload(600, 200)
	for icon, want := range map[string]struct{ first, sizes, kind, fallback string }{
		square:                         {square, "512x512", "image/png", ""},
		wide:                           {wide, "600x200", "image/png", "/icon-192.png"},
		"https://example.com/sign.png": {"https://example.com/sign.png", "any", "", ""},
		"/api/v1/media/00000000000000000000000000000000": {"/api/v1/media/00000000000000000000000000000000", "any", "", "/icon-192.png"},
	} {
		var a domain.App
		s.ok("POST", "/apps", domain.App{Name: "Harbor Coffee", Slug: "s" + domain.NewID()[20:], Access: domain.AppPublic, Icon: icon, Theme: domain.AppTheme{Mode: "light"}}, &a)
		_, raw := s.do("", "GET", "/apps/"+a.ID+"/manifest.webmanifest", nil)
		var m webManifest
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		if a.Icon != icon || m.Color != "#ffffff" || len(m.Icons) == 0 || m.Icons[0].Src != want.first || m.Icons[0].Sizes != want.sizes || m.Icons[0].Type != want.kind {
			t.Errorf("%s: %s", icon, raw)
		}
		if got := len(m.Icons) > 1 && m.Icons[1].Src == want.fallback; got != (want.fallback != "") {
			t.Errorf("%s: a phone needs the product's icon too (%v): %s", icon, want.fallback != "", raw)
		}
		if _, page := s.do("", "GET", "/apps/"+a.ID, nil); !strings.Contains(page, `"icon":"`+icon+`"`) {
			t.Errorf("the page does not know its icon: %s", page)
		}
	}
	if code, raw := s.do(s.member, "POST", "/workspaces/"+s.ws+"/apps", map[string]any{"name": "Bad", "icon": "javascript:alert(1)"}); code != http.StatusBadRequest || !strings.Contains(raw, "icon") {
		t.Errorf("an icon that is not a picture's address: %d %s", code, raw)
	}
}

// A personal link leads to the domain of the app as soon as it has one, and
// opens it there; the app says that address to its editors.
func TestPersonalLinkAtTheDomainOfTheApp(t *testing.T) {
	s := newAppServer(t)
	a := s.app(domain.AppRestricted)
	link := func(s *appServer) (key, path, at string) {
		t.Helper()
		var out struct{ Key, Path, URL string }
		s.ok("POST", "/apps/"+a.ID+"/links", map[string]any{"label": "Ana Lima"}, &out)
		return out.Key, out.Path, out.URL
	}
	key, path, at := link(s)
	if at != "" || path != "/apps/"+a.ID+"#key="+key {
		t.Errorf("without a domain: %q %q", path, at)
	}
	there := s.domain("harbor.example.com", "app/harbor-coffee")
	port := s.server[strings.LastIndex(s.server, ":"):]
	key, _, at = link(s)
	if want := "http://harbor.example.com" + port + "/#key=" + key; at != want {
		t.Errorf("the link is %q, want %q", at, want)
	}
	var mine struct{ URL string }
	if s.ok("GET", "/apps/"+a.ID, nil, &mine); mine.URL != "http://harbor.example.com"+port {
		t.Errorf("the app is at %q", mine.URL)
	}
	if out, err := ctlCLI(t, "", "app", "link", "create", "harbor-coffee", "--for", "Bruno Reis"); err != nil || !strings.Contains(out, "http://harbor.example.com"+port+"/#key=") {
		t.Errorf("capi app link create: %v %s", err, out)
	}
	// Opened there, the key is traded for a cookie of that address.
	if code, raw := there.do("", "POST", "/apps/"+a.ID+"/enter", map[string]any{"key": key}); code != http.StatusNoContent {
		t.Fatalf("entering at the domain: %d %s", code, raw)
	}
	if code, raw := there.do(appLinkCookie(a.ID)+"="+key, "GET", "/apps/"+a.ID, nil); code != http.StatusOK {
		t.Errorf("the app at its domain: %d %s", code, raw)
	}
	// A path of a domain works the same.
	there = s.domain("example.org", "{/shop: app/harbor-coffee}")
	if code, raw := there.do(appLinkCookie(a.ID)+"="+key, "GET", "/apps/"+a.ID, nil); code != http.StatusOK {
		t.Errorf("the app at a path of a domain: %d %s", code, raw)
	}
}
