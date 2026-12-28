package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"capivaraflow/docs"
	"capivaraflow/internal/config"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/manifest"
	"capivaraflow/internal/modules"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/nodes/native"
)

// The guide (docs/guide) is what people read to use capivaraflow and what the
// assistant writes from, so what it says is checked: its pages are all in the
// index, its links and pictures exist, its examples would be accepted, its
// commands are there, and it reads as a guide and not as notes on the code.
// (The names on the screen are checked by the interface's tests: guideNames.)

const guideDir = "../../docs/guide"

// guidePages are the pages to check: those in GUIDE_PAGES (while writing), or all.
func guidePages(t *testing.T) map[string]string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(guideDir, "*.md"))
	out := map[string]string{}
	only := strings.Fields(os.Getenv("GUIDE_PAGES"))
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".md")
		if len(only) > 0 && !slices.Contains(only, name) || name == "README" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[name] = string(b)
	}
	return out
}

func TestGuideIndex(t *testing.T) {
	if os.Getenv("GUIDE_PAGES") != "" {
		t.Skip("only some pages are being checked")
	}
	g := docs.Guide()
	if g.Title == "" || g.Intro == "" || len(g.Groups) < 5 {
		t.Fatalf("the index has the title %q, %d characters before its groups and %d groups", g.Title, len(g.Intro), len(g.Groups))
	}
	files := guidePages(t)
	listed := map[string]bool{}
	for _, group := range g.Groups {
		if group.About == "" || len(group.Pages) == 0 {
			t.Errorf("group %q: say who it is for, and list its pages", group.Title)
		}
		for _, p := range group.Pages {
			if listed[p.Name] {
				t.Errorf("%s is listed twice", p.Name)
			}
			listed[p.Name] = true
			title, _, _ := strings.Cut(files[p.Name], "\n")
			if title != "# "+p.Title {
				t.Errorf("%s: the index calls it %q and the page starts with %q", p.Name, p.Title, title)
			}
			if utf8.RuneCountInString(p.Title) > 34 || utf8.RuneCountInString(p.Summary) > 130 {
				t.Errorf("%s: a title fits a menu (34 characters) and a summary one line (130)", p.Name)
			}
		}
	}
	for name := range files {
		if !listed[name] {
			t.Errorf("docs/guide/%s.md is not in the index (docs/guide/README.md)", name)
		}
	}
}

var (
	guideFence   = regexp.MustCompile("(?ms)^```([^\n]*)\n(.*?)^```[ ]*$")
	guideLink    = regexp.MustCompile(`(!?)\[([^\]]*)\]\(([^)\s]+)\)`)
	guideHeading = regexp.MustCompile(`(?m)^(#{1,6}) +(.+?)$`)
	guideSource  = regexp.MustCompile(`\binternal/|\.go\b|\bgoroutine|\bstruct\b|\bnode type\b|n8n|Zapier|Portainer|Kubernetes|\bk8s\b|\bk3s\b|Coolify|Retool`)
	guideEmoji   = regexp.MustCompile(`[\x{1F300}-\x{1FAFF}\x{2600}-\x{27BF}]`)
)

func guideAnchors(text string) map[string]bool {
	out := map[string]bool{}
	for _, m := range guideHeading.FindAllStringSubmatch(guideFence.ReplaceAllString(text, ""), -1) {
		out[domain.SlugOf(strings.NewReplacer("*", "", "`", "").Replace(m[2]))] = true
	}
	return out
}

func TestGuideLinks(t *testing.T) {
	all := map[string]bool{}
	for _, p := range docs.GuidePages() {
		all[p.Name] = true
	}
	for name, text := range guidePages(t) {
		for _, m := range guideLink.FindAllStringSubmatch(guideFence.ReplaceAllString(text, ""), -1) {
			picture, words, to := m[1] == "!", m[2], m[3]
			if picture {
				rest, ok := strings.CutPrefix(to, "../../internal/ui/web/static/guide/en/")
				if !ok || strings.TrimSpace(words) == "" {
					t.Errorf("%s: picture %s: it is ../../internal/ui/web/static/guide/en/NAME.webp, with words that say what it shows", name, to)
					continue
				}
				for _, lang := range []string{"en", "pt-BR", "es"} {
					if _, err := os.Stat(filepath.Join("../ui/web/static/guide", lang, rest)); err != nil && os.Getenv("GUIDE_PAGES") == "" {
						t.Errorf("%s: there is no picture %s in %s", name, rest, lang)
					}
				}
				continue
			}
			if strings.HasPrefix(to, "https://") {
				continue
			}
			page, anchor, _ := strings.Cut(to, "#")
			target := name
			if page != "" {
				target = strings.TrimSuffix(page, ".md")
				if !strings.HasSuffix(page, ".md") || !all[target] {
					t.Errorf("%s: the link %s leads to no page of the guide", name, to)
					continue
				}
			}
			if anchor != "" {
				b, err := os.ReadFile(filepath.Join(guideDir, target+".md"))
				if err != nil && os.Getenv("GUIDE_PAGES") != "" {
					continue // being written
				}
				if !guideAnchors(string(b))[anchor] {
					t.Errorf("%s: %s has no heading #%s", name, target, anchor)
				}
			}
		}
	}
}

// A block of YAML is a file capi apply takes, unless the word after "yaml"
// says otherwise: "config" is a server's settings, "module" a module.yaml and
// "part" a piece of a file, which only has to be YAML.
func TestGuideExamples(t *testing.T) {
	reg := nodes.NewRegistry()
	reg.Register(core.All()...)
	reg.Register(native.All()...)
	cat := manifest.NewCatalog(reg.List())
	cat.ConnectionID = func(string) (string, bool) { return "x", true }
	root := newRoot()
	for name, text := range guidePages(t) {
		for _, m := range guideFence.FindAllStringSubmatch(text, -1) {
			info, body := strings.Fields(m[1]), m[2]
			at := name + ": " + strings.SplitN(strings.TrimSpace(body), "\n", 2)[0]
			if len(info) == 0 {
				t.Errorf("%s: say what the block is after its ``` (yaml, bash, json, text…)", at)
				continue
			}
			switch info[0] {
			case "yaml":
				for _, problem := range guideYAML(body, slices.Concat(info, []string{""})[1], cat) {
					t.Errorf("%s: %s", at, problem)
				}
			case "bash":
				for _, line := range strings.Split(strings.ReplaceAll(body, "\\\n", " "), "\n") {
					if problem := guideCommand(root, line); problem != "" {
						t.Errorf("%s: %s: %s", name, line, problem)
					}
				}
			}
		}
	}
}

func guideYAML(body, what string, cat manifest.Catalog) (out []string) {
	switch what {
	case "part":
		var v any
		if err := yaml.Unmarshal([]byte(body), &v); err != nil {
			out = append(out, err.Error())
		}
		return out
	case "config":
		for _, p := range config.Validate([]byte(body)) {
			out = append(out, p.String())
		}
		return out
	case "module":
		if _, err := modules.Parse([]byte(body)); err != nil {
			out = append(out, err.Error())
		}
		return out
	case "":
	default:
		return []string{"yaml " + what + " is none of part, config, module"}
	}
	kind, err := manifest.Kind([]byte(strings.SplitN(body, "\n---", 2)[0]))
	if err != nil {
		return []string{err.Error()}
	}
	switch kind {
	case "workflow":
		w, probs := manifest.Parse([]byte(body))
		if w != nil {
			_, more := manifest.Build(w, cat, nil)
			probs = append(probs, more...)
		}
		for _, p := range probs {
			out = append(out, p.String())
		}
	case "app":
		a, err := manifest.ParseApp([]byte(body))
		if err == nil {
			err = a.Normalize()
		}
		if err != nil {
			return []string{err.Error()}
		}
		for _, p := range a.Pages {
			for _, b := range p.AllBlocks() {
				for k := range b.Props {
					if !slices.Contains(domain.AppBlockProps[b.Type], k) {
						out = append(out, "a "+b.Type+" has no "+k)
					}
				}
			}
		}
	case "table":
		if _, err := manifest.ParseTable([]byte(body)); err != nil {
			return []string{err.Error()}
		}
	default:
		objs, err := resource.Decode([]byte(body))
		if err != nil {
			return []string{err.Error()}
		}
		for _, o := range objs {
			k := resource.KindOf(o.Kind)
			if k == nil {
				out = append(out, "no kind "+o.Kind)
				continue
			}
			for f := range o.Spec {
				if !slices.ContainsFunc(k.Fields, func(x resource.Field) bool { return x.Name == f }) {
					out = append(out, o.Ref()+": no field "+f)
				}
			}
			for _, f := range k.Fields {
				// A template fills in the image and the rest.
				if _, has := o.Spec[f.Name]; f.Required && !has && o.Spec["template"] == nil {
					out = append(out, o.Ref()+": lacks "+f.Name)
				}
			}
		}
	}
	return out
}

// guideCommand says what is wrong with a line that calls capi: no such
// command, or a flag it does not take.
func guideCommand(root *cobra.Command, line string) string {
	line, _, _ = strings.Cut(line, " #")
	for _, part := range regexp.MustCompile(`\s(?:\||&&|;)\s|\$\(`).Split(line, -1) {
		part = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(part), "sudo "))
		part = regexp.MustCompile(`^(?:[A-Z_]+=\S+ +)+`).ReplaceAllString(part, "")
		if !strings.HasPrefix(part, "capi ") {
			continue
		}
		words := strings.Fields(regexp.MustCompile(`"[^"]*"|'[^']*'`).ReplaceAllString(part, "x"))[1:]
		found, rest, err := root.Find(words)
		if err != nil || found == root && !strings.HasPrefix(words[0], "-") {
			return "no such command"
		}
		if found.HasAvailableSubCommands() && found.RunE == nil && len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			return "no command " + rest[0] + " in " + found.CommandPath()
		}
		found.InitDefaultHelpFlag()
		for _, w := range words {
			if w == "--" {
				break
			}
			name, _, _ := strings.Cut(strings.TrimLeft(w, "-"), "=")
			switch {
			case strings.HasPrefix(w, "--"):
				if found.Flags().Lookup(name) == nil && found.InheritedFlags().Lookup(name) == nil {
					return "no flag --" + name
				}
			case len(w) == 2 && w[0] == '-':
				if found.Flags().ShorthandLookup(name) == nil && found.InheritedFlags().ShorthandLookup(name) == nil {
					return "no flag -" + name
				}
			}
		}
	}
	return ""
}

// A guide is read by people who are doing something: a line that says what
// the page is for, short paragraphs under headings, nothing about the code.
func TestGuideReads(t *testing.T) {
	for name, text := range guidePages(t) {
		if n := len(text); n < 1200 || n > 16000 {
			t.Errorf("%s: %d characters: a page has between 1200 and 16000 (split it, or put two together)", name, n)
		}
		prose := guideFence.ReplaceAllString(text, "")
		lines := strings.Split(strings.TrimSpace(prose), "\n")
		if len(lines) < 3 || lines[1] != "" || lines[2] == "" || strings.ContainsAny(lines[2][:1], "#>-|!1") {
			t.Errorf("%s: after the title comes a line that says what the page is for", name)
		}
		if n := strings.Count(prose, "\n## "); n < 2 {
			t.Errorf("%s: %d headings (##): two at least, each a thing to do or to know", name, n)
		}
		if strings.Count(prose, "\n# ") > 0 {
			t.Errorf("%s: only the title is a #", name)
		}
		for _, par := range strings.Split(prose, "\n\n") {
			if n := utf8.RuneCountInString(par); n > 520 && !strings.HasPrefix(par, "|") && !strings.HasPrefix(par, "- ") && !strings.HasPrefix(par, "1. ") {
				t.Errorf("%s: a paragraph of %d characters (520 at most): %.60s…", name, n, par)
			}
		}
		for _, item := range regexp.MustCompile(`(?m)^\s*(?:-|\d+\.) .+(?:\n {2,}\S.*)*`).FindAllString(prose, -1) {
			if n := utf8.RuneCountInString(item); n > 420 {
				t.Errorf("%s: an item of %d characters (420 at most): %.60s…", name, n, item)
			}
		}
		// A picture's address is a folder of the project; its words are not.
		if w := guideSource.FindString(guideLink.ReplaceAllString(prose, "$2")); w != "" {
			t.Errorf("%s: %q: the guide speaks of what people see and do, not of the code nor of other products", name, w)
		}
		if w := guideEmoji.FindString(text); w != "" {
			t.Errorf("%s: no emoji (%s)", name, w)
		}
	}
}

// The page of all the steps has every step that comes with capivaraflow, by
// the name on the screen and the name in files, and no other.
func TestGuideSteps(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(guideDir, "steps.md"))
	if err != nil {
		t.Fatal(err)
	}
	said := map[string]string{}
	for _, m := range regexp.MustCompile("(?m)^\\| \\*\\*([^*]+)\\*\\* \\| `([a-z.A-Z]+)` \\|").FindAllStringSubmatch(string(b), -1) {
		said[m[2]] = m[1]
	}
	for _, n := range append(core.All(), native.All()...) {
		d := n.Descriptor()
		if name, ok := said[d.Type]; !ok {
			t.Errorf("the step %s (%s) is not on the page", d.Type, d.DisplayName)
		} else if name != d.DisplayName {
			t.Errorf("the page calls %s %q; on the screen it is %q", d.Type, name, d.DisplayName)
		}
		delete(said, d.Type)
	}
	for typ, name := range said {
		t.Errorf("there is no step %s (%s)", typ, name)
	}
}

// Every word the guide explains has its translation in guide/terms.json, so
// that a site in another language calls each thing by one name. Those here are
// the same everywhere, or change with the sentence.
func TestGuideWordsAreTranslated(t *testing.T) {
	free := strings.Fields("API CSV DNS Dockerfile Feed git HTML IMAP JSON Markdown MCP Proxy Push root Script SMTP SQL SSH sudo Terminal Token VPN Webhook XML YAML" +
		" Branch Request Schedule")
	known := map[string]bool{"HTTP and HTTPS": true}
	for _, w := range free {
		known[w] = true
	}
	for en := range docs.Words().Terms {
		word, _, _ := strings.Cut(strings.TrimPrefix(en, "to "), " of a ")
		known[strings.ToUpper(word[:1])+word[1:]] = true
	}
	page, err := docs.GuideFile("words.md")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(page)) {
		word, ok := strings.CutPrefix(line, "| ")
		if !ok || strings.HasPrefix(line, "| Word |") {
			continue
		}
		word, _, _ = strings.Cut(word, " |")
		for _, w := range strings.Split(strings.ReplaceAll(word, " and column", ""), ", or ") {
			if !known[w] && !known[strings.ToUpper(w[:1])+w[1:]] {
				t.Errorf("guide/terms.json has no translation of %q", w)
			}
		}
	}
	for en, here := range docs.Words().Terms {
		if here["pt-BR"] == "" || here["es"] == "" {
			t.Errorf("%q has no name in pt-BR or in es", en)
		}
	}
}
