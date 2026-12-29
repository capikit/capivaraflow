package modules

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/nodes"
	"capivaraflow/internal/script"
)

func TestSources(t *testing.T) {
	for in, want := range map[string][2]string{
		"owner/repo":                                        {"https://codeload.github.com/owner/repo/zip/HEAD", ""},
		"owner/repo/modules/shop@v1.2.0":                    {"https://codeload.github.com/owner/repo/zip/v1.2.0", "modules/shop"},
		"https://github.com/owner/repo.git":                 {"https://codeload.github.com/owner/repo/zip/HEAD", ""},
		"https://github.com/owner/repo/tree/main/shop":      {"https://codeload.github.com/owner/repo/zip/main", "shop"},
		"gitlab.com/group/project":                          {"https://gitlab.com/group/project/-/archive/HEAD/project.zip", ""},
		"https://gitlab.com/group/sub/project@v2":           {"https://gitlab.com/group/sub/project/-/archive/v2/project.zip", ""},
		"gitlab.com/group/project/-/modules/shop@v2":        {"https://gitlab.com/group/project/-/archive/v2/project.zip", "modules/shop"},
		"https://gitlab.com/group/project/-/tree/main/shop": {"https://gitlab.com/group/project/-/archive/main/project.zip", "shop"},
		"https://gitlab.com/group/project/-/tree/main":      {"https://gitlab.com/group/project/-/archive/main/project.zip", ""},
		"https://example.com/shop.zip":                      {"https://example.com/shop.zip", ""},
	} {
		url, sub, err := Resolve(in)
		if err != nil || url != want[0] || sub != want[1] {
			t.Errorf("%s: %s %q %v", in, url, sub, err)
		}
	}
	for _, in := range []string{"", "shop", "http://example.com/shop.zip", "owner/repo@../x", "gitlab.com/project", "gitlab.com/a/b@..", "https://example.com/owner/repo", "example.com/owner/repo"} {
		if url, _, err := Resolve(in); err == nil {
			t.Errorf("%q was accepted: %s", in, url)
		}
	}
}

// A person sees what a community module is before anything is installed, and
// gets exactly that or nothing.
func TestCommunityModuleIsSeenFirst(t *testing.T) {
	served := map[string]string{"module.yaml": faceManifest, "art/logo.svg": drawing, "art/dark.svg": drawing,
		"locales/pt-BR.json": `{"Orders of a shop.": "Pedidos de uma loja."}`, "locales/es.json": `{"Day": "Día"}`}
	reg := nodes.NewRegistry()
	m := &Manager{Dir: t.TempDir(), Registry: reg, JS: script.New(time.Second),
		Fetch: func(context.Context, string) ([]byte, error) { return zipOf(t, served), nil }}
	ctx := context.Background()
	seen, err := m.Preview(ctx, "owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	if !seen.Community || seen.Included || seen.Digest == "" || len(seen.Hosts) != 1 || seen.Source != "owner/repo" {
		t.Errorf("preview: %+v", seen)
	}
	// What it says of itself is read in the person's language, before its
	// texts are among the installed modules'.
	if len(seen.Descriptions) != 1 || seen.Descriptions["pt-BR"] != "Pedidos de uma loja." {
		t.Errorf("the description in other languages: %v", seen.Descriptions)
	}
	if len(m.List()) != 0 || len(reg.List()) != 0 {
		t.Fatal("looking at a module installed it")
	}
	served["module.yaml"] = strings.Replace(faceManifest, "hosts: [shop.example.com]", "hosts: [shop.example.com, other.example.com]", 1)
	if _, err := m.Install(ctx, "owner/repo", seen.Digest); !errors.Is(err, ErrChanged) || len(m.List()) != 0 {
		t.Fatalf("something else was installed than what was seen: %v", err)
	}
	served["module.yaml"] = faceManifest
	info, err := m.Install(ctx, "owner/repo", seen.Digest)
	if err != nil || !info.Community || info.Digest != seen.Digest {
		t.Fatalf("install: %+v %v", info, err)
	}
	if d := reg.List()[0]; !d.Community {
		t.Errorf("its steps do not say they are from the community: %+v", d)
	}
	// The same after a restart.
	again := &Manager{Dir: m.Dir, Registry: nodes.NewRegistry(), JS: m.JS}
	if err := again.LoadAll(); err != nil || len(again.List()) != 1 || again.List()[0].Digest != seen.Digest || !again.List()[0].Community {
		t.Errorf("after a restart: %+v %v", again.List(), err)
	}
	m.Fetch = func(context.Context, string) ([]byte, error) { return nil, errors.New("offline") }
	if _, err := m.Preview(ctx, "owner/repo"); err == nil {
		t.Error("a source that does not answer was previewed")
	}
	if _, err := m.Install(ctx, "nothing", ""); err == nil {
		t.Error("a bad source was installed")
	}
}

func TestDigestNamesTheContent(t *testing.T) {
	a := digestOf(map[string][]byte{"a": []byte("bc"), "d": []byte("")})
	if a != digestOf(map[string][]byte{"d": []byte(""), "a": []byte("bc")}) {
		t.Error("the order of the files changed it")
	}
	if a == digestOf(map[string][]byte{"ab": []byte("c"), "d": []byte("")}) {
		t.Error("a moved letter did not change it")
	}
}
