package manifest

import (
	"errors"
	"strings"
	"testing"
)

// What comes after --- in a file of a workflow, an app or a table is not
// left out unseen.
func TestOneThingPerFile(t *testing.T) {
	const more = "---\nkind: volume\nname: files\n"
	for what, c := range map[string]struct {
		file  string
		parse func([]byte) error
	}{
		"table": {"table: clients\ncolumns: [{name: a, type: text}]\n", func(b []byte) error { _, err := ParseTable(b); return err }},
		"app":   {"app: Clients\nslug: clients\npages: [{title: Home}]\n", func(b []byte) error { _, err := ParseApp(b); return err }},
		"workflow": {"workflow: Hello\nsteps:\n  - {name: Start, type: trigger.manual}\n", func(b []byte) error {
			if _, p := Parse(b); len(p) > 0 {
				return errors.New(p[0].Message)
			}
			return nil
		}},
	} {
		for _, end := range []string{"", "---\n", "---\n# nothing\n"} {
			if err := c.parse([]byte(c.file + end)); err != nil {
				t.Errorf("%s with %q: %v", what, end, err)
			}
		}
		if err := c.parse([]byte(c.file + more)); err == nil || !strings.Contains(err.Error(), "a file of its own") {
			t.Errorf("%s with more: %v", what, err)
		}
		if err := c.parse([]byte(c.file + "---\n{")); err == nil {
			t.Errorf("%s with something broken after it passed", what)
		}
	}
}
