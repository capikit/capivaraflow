package api

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The messages people meet most (signing in, permissions, checks of a form)
// are shown in their language: the interface looks them up in said.json by the
// words the server answers with. One reworded here has to be reworded there,
// or people read it in English again.
func TestSaidMessagesAreTheServers(t *testing.T) {
	b, err := os.ReadFile("../ui/web/src/lib/i18n/said.json")
	if err != nil {
		t.Fatal(err)
	}
	var said map[string][2]string
	if err := json.Unmarshal(b, &said); err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	err = filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "ui" {
			return filepath.SkipDir
		}
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			b, err := os.ReadFile(path)
			all.Write(b)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	place := regexp.MustCompile(`\\\{\d\\\}`)
	for en, texts := range said {
		// {1} is what the server writes there with %q, %s, %v or %d.
		if !regexp.MustCompile(`"` + place.ReplaceAllString(regexp.QuoteMeta(en), "%[qsvd]") + `"`).MatchString(all.String()) {
			t.Errorf("no message of the server reads %q", en)
		}
		for _, text := range texts {
			if text == "" || strings.Count(text, "{") != strings.Count(en, "{") {
				t.Errorf("%q is written %q", en, text)
			}
		}
	}
	// What a role does not allow is among them, whole.
	for a, msg := range whoMay {
		if _, ok := said[msg]; !ok {
			t.Errorf("%s: %q has no translation in said.json", a, msg)
		}
	}
}
