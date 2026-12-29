package modules

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"capivaraflow/internal/nodes"
)

// What a module shows of itself: its own logo and its texts in the
// interface's other languages. Both come in its folder, so a module needs
// nothing from capivaraflow's own set.

const (
	maxLogo  = 64 << 10
	maxTexts = 512 << 10
	// maxTextLength is the longest translation, in bytes.
	maxTextLength = 4000
)

// Locales are the interface's languages besides English, in which a module's
// own texts are written.
var Locales = []string{"pt-BR", "es"}

// face is a module's logo files and translations.
type face struct {
	light, dark []byte
	texts       map[string]map[string]string // locale, English text, translation
}

func isLogo(icon string) bool { return strings.HasSuffix(icon, ".svg") }

func checkLogoName(name string) error {
	if name != "" && (!isLogo(name) || path.Clean(name) != name || strings.HasPrefix(name, "/") || strings.HasPrefix(name, "..")) {
		return fmt.Errorf("%q must be a .svg file inside the module", name)
	}
	return nil
}

func readFace(root fs.FS, man Manifest) (face, error) {
	var f face
	for _, l := range []struct {
		name string
		to   *[]byte
	}{{man.Icon, &f.light}, {man.IconDark, &f.dark}} {
		if !isLogo(l.name) {
			continue
		}
		b, err := fs.ReadFile(root, l.name)
		if err != nil {
			return f, fmt.Errorf("icon: %w", err)
		}
		if err := checkSVG(b); err != nil {
			return f, fmt.Errorf("icon %s: %w", l.name, err)
		}
		*l.to = b
	}
	for _, loc := range Locales {
		name := "locales/" + loc + ".json"
		b, err := fs.ReadFile(root, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return f, err
		}
		if len(b) > maxTexts {
			return f, fmt.Errorf("%s is larger than %d KB", name, maxTexts>>10)
		}
		var t map[string]string
		if err := json.Unmarshal(b, &t); err != nil {
			return f, fmt.Errorf("%s must hold {\"English text\": \"translation\"}: %w", name, err)
		}
		own := man.texts()
		for en, tr := range t {
			if len(tr) > maxTextLength {
				return f, fmt.Errorf("%s: the translation of %q is too long", name, en)
			}
			// Only the module's own texts: it does not reword anything else.
			if !own[en] || strings.TrimSpace(tr) == "" {
				delete(t, en)
			}
		}
		if f.texts == nil {
			f.texts = map[string]map[string]string{}
		}
		f.texts[loc] = t
	}
	return f, nil
}

// each is a text in the languages it is translated to, by locale.
func (f face) each(text string) map[string]string {
	out := map[string]string{}
	for loc, t := range f.texts {
		if tr := t[text]; tr != "" {
			out[loc] = tr
		}
	}
	return out
}

// texts are the module's texts a person reads.
func (m *Manifest) texts() map[string]bool {
	out := map[string]bool{m.Name: true, m.Description: true}
	var params func([]nodes.ParamSpec)
	params = func(ps []nodes.ParamSpec) {
		for _, p := range ps {
			out[p.Label], out[p.Description], out[p.Placeholder] = true, true, true
			for _, o := range p.Options {
				out[o.Label] = true
			}
			params(p.Fields)
		}
	}
	for _, n := range m.Nodes {
		out[n.DisplayName], out[n.Description] = true, true
		params(n.Params)
	}
	for _, t := range m.Triggers {
		out[t.DisplayName], out[t.Description] = true, true
		params(t.Params)
	}
	for _, c := range m.Credentials {
		out[c.DisplayName] = true
		params(c.Fields)
		if c.OAuth != nil {
			out[c.OAuth.Help] = true
		}
	}
	delete(out, "")
	return out
}

// checkSVG accepts a plain drawing: no scripts, no other documents inside
// and nothing loaded from elsewhere. The interface also draws it only as a
// picture, where a browser runs and loads nothing.
func checkSVG(b []byte) error {
	if len(b) > maxLogo {
		return fmt.Errorf("larger than %d KB", maxLogo>>10)
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	root := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("not a valid SVG: %w", err)
		}
		switch x := tok.(type) {
		case xml.Directive:
			return errors.New("it may not declare a document type")
		case xml.CharData:
			if err := plainStyle(string(x)); err != nil {
				return err
			}
		case xml.StartElement:
			name := strings.ToLower(x.Name.Local)
			if !root && name != "svg" {
				return errors.New("not an SVG")
			}
			root = true
			switch name {
			case "script", "foreignobject", "iframe", "object", "embed", "image", "audio", "video", "a", "set", "animate", "animatetransform", "animatemotion":
				return fmt.Errorf("<%s> is not allowed in an icon", x.Name.Local)
			}
			for _, a := range x.Attr {
				key := strings.ToLower(a.Name.Local)
				if strings.HasPrefix(key, "on") {
					return fmt.Errorf("the attribute %s is not allowed in an icon", a.Name.Local)
				}
				if (key == "href" || key == "src") && !strings.HasPrefix(a.Value, "#") {
					return errors.New("an icon may not load anything from elsewhere")
				}
				if err := plainStyle(a.Value); err != nil {
					return err
				}
			}
		}
	}
	if !root {
		return errors.New("not an SVG")
	}
	return nil
}

func plainStyle(s string) error {
	l := strings.ToLower(strings.Join(strings.Fields(s), ""))
	if strings.Contains(l, "@import") || strings.Contains(l, "javascript:") || strings.Contains(l, "image-set(") || strings.Contains(l, `\`) {
		return errors.New("an icon may not load anything from elsewhere")
	}
	for rest := l; ; {
		i := strings.Index(rest, "url(")
		if i < 0 {
			return nil
		}
		rest = rest[i+4:]
		if !strings.HasPrefix(strings.TrimLeft(rest, `"'`), "#") {
			return errors.New("an icon may not load anything from elsewhere")
		}
	}
}

// dress gives a step type the module's logo: addresses that change with the
// drawing, so a browser may keep it.
func (m *Manifest) dress(d *nodes.Descriptor) {
	if isLogo(d.Icon) {
		d.Icon = "puzzle" // the module's logo is drawn instead
	}
	d.Logo, d.LogoDark, d.Community = m.logo, m.logoDark, m.community
}

func (m *Manifest) setLogo(f face) {
	at := func(b []byte, theme string) string {
		if b == nil {
			return ""
		}
		sum := sha256.Sum256(b)
		return "/api/v1/modules/" + m.Module + "/icon?theme=" + theme + "&v=" + hex.EncodeToString(sum[:6])
	}
	m.logo, m.logoDark = at(f.light, "light"), at(f.dark, "dark")
}

// Logo is a module's own icon (dark: the one for the dark theme, when it
// has one), or nil.
func (m *Manager) Logo(id string, dark bool) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	in := m.mods[id]
	if in == nil {
		return nil
	}
	if dark && in.face.dark != nil {
		return in.face.dark
	}
	return in.face.light
}

// Texts are the translations every module brings for one language, by
// English text. Where two modules word the same text, the official
// ones win.
func (m *Manager) Texts(locale string) map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]string{}
	for _, included := range []bool{false, true} {
		for _, in := range m.mods {
			if in.info.Included != included {
				continue
			}
			for en, tr := range in.face.texts[locale] {
				out[en] = tr
			}
		}
	}
	return out
}
