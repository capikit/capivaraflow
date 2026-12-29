package api

import (
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif" // the formats of the media library Go reads
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"net/url"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/media"
	"capivaraflow/internal/routing"
)

// Where an app is: at /apps/<id> of capivaraflow, and at the domain that leads
// to it when there is one. People are given the second; a phone keeps on its
// home screen the one it was opened at.

// appAt is an app as its editors read it, with the address people open it at.
type appAt struct {
	domain.App
	// URL is the app at its own domain, left out when none leads to it.
	URL string `json:"url,omitempty"`
}

// appURL is the app at its own domain ("" without one), with no slash at the
// end.
func (s *Server) appURL(r *http.Request, id string) string {
	if s.Infra == nil {
		return ""
	}
	own := &url.URL{Scheme: "http", Host: r.Host}
	if s.secureRequest(r) {
		own.Scheme = "https"
	}
	return s.Infra.Routes.AppURL(id, own, own.Scheme == "https" && r.TLS == nil)
}

// appManifest is what a phone or a computer reads when somebody puts the page
// on the home screen: the icon opens this app, under its own name, and not
// the panel. It answers who may open the app and nobody else.
func (s *Server) appManifest(w http.ResponseWriter, r *http.Request) {
	a, _, ok := s.openApp(w, r)
	if !ok {
		return
	}
	start, own := "/apps/"+a.ID, ""
	if base, ok := routing.AppBase(r.Context()); ok { // at a domain, where all of it is under its path
		start = (&url.URL{Path: base}).EscapedPath()
		own = strings.TrimSuffix(start, "/")
	}
	// While it opens, and around it: the colour of its page.
	colour := a.Theme.Background
	switch {
	case colour != "":
	case a.Theme.Mode == "light":
		colour = "#ffffff"
	default:
		colour = "#17181c"
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "private, no-cache")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": start, "start_url": start, "scope": start, "display": "standalone",
		"name": a.Name, "short_name": a.Name, "description": a.Description,
		"background_color": colour, "theme_color": colour,
		"icons": s.appIcons(r, a.Icon, own),
	})
}

// appIcons lists the pictures a phone may draw the app with: its own or,
// without one a phone takes (square, 192 pixels or more, PNG or WebP),
// capivaraflow's. at is the path the server's own files are under there.
func (s *Server) appIcons(r *http.Request, icon, at string) []map[string]string {
	var out []map[string]string
	if icon != "" {
		own := map[string]string{"src": icon, "sizes": "any"}
		fits := true
		if strings.HasPrefix(icon, "/api/v1/") {
			own["src"] = at + icon
		}
		if id, ok := strings.CutPrefix(icon, media.Path("")); ok && s.Media != nil {
			it, f, err := s.Media.Open(r.Context(), id)
			if err != nil {
				fits = false
			} else {
				defer f.Close()
				own["type"] = it.Type
				fits = it.Type == "image/png" || it.Type == "image/webp"
				if c, _, err := image.DecodeConfig(f); err == nil {
					own["sizes"] = fmt.Sprintf("%dx%d", c.Width, c.Height)
					fits = fits && c.Width == c.Height && c.Width >= 192
				}
			}
		}
		if out = append(out, own); fits {
			return out
		}
	}
	return append(out,
		map[string]string{"src": at + "/icon-192.png", "sizes": "192x192", "type": "image/png"},
		map[string]string{"src": at + "/icon-512.png", "sizes": "512x512", "type": "image/png"},
		map[string]string{"src": at + "/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"})
}
