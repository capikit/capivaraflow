package api

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// Every action the server records reads as a sentence on the Activity screens:
// it has its words in the interface's dictionary.
func TestRecordedActionsHaveTheirWords(t *testing.T) {
	dict, err := os.ReadFile("../ui/web/src/lib/i18n/dict.ts")
	if err != nil {
		t.Fatal(err)
	}
	recorded := regexp.MustCompile(`(?:\bAction:\s*|\baudit[A-Za-z]*\([^"\n]*)"([a-z]+(?:\.[a-zA-Z]+)+)"`)
	seen := map[string]bool{}
	err = filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "web" {
			return filepath.SkipDir
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range recorded.FindAllStringSubmatch(string(src), -1) {
			seen[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) < 60 {
		t.Fatalf("only %d recorded actions found: the way they are recorded changed", len(seen))
	}
	var missing []string
	for action := range seen {
		if !strings.Contains(string(dict), "'audit."+action+"':") && !strings.Contains(string(dict), `"audit.`+action+`":`) {
			missing = append(missing, action)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("no words in dict.ts for: %s", strings.Join(missing, " "))
	}
}

// What happened to the server itself is for administrators, and is filtered
// like a workspace's: several kinds of action at once.
func TestTheServersOwnActivity(t *testing.T) {
	f := ctlServer(t)
	ctx := t.Context()
	for _, action := range []string{"auth.login", "user.create", "module.install"} {
		if err := f.st.Audit(ctx, domain.AuditEvent{Actor: "user", UserID: f.admin.ID, Action: action, Target: "ana@example.com", IP: "203.0.113.7"}); err != nil {
			t.Fatal(err)
		}
	}
	ctlOK(t, "workspace", "project", "create", "Finance") // recorded in the workspace
	all := ctlOK(t, "admin", "audit")
	has(t, all, "auth.login", "user.create", "module.install", "FROM", "203.0.113.7")
	if strings.Contains(all, "project.create") {
		t.Errorf("a workspace's event is among the server's:\n%s", all)
	}
	some := ctlOK(t, "admin", "audit", "--action", "auth.,user.")
	has(t, some, "auth.login", "user.create")
	if strings.Contains(some, "module.install") {
		t.Errorf("an action nobody asked for is listed:\n%s", some)
	}
	has(t, ctlOK(t, "admin", "audit", "-o", "csv"), "time,actor,user", "auth.login")
	has(t, ctlOK(t, "workspace", "audit", "--action", "project.,member."), "project.create")

	member := &domain.User{Email: "bruno@example.com", Name: "Bruno Reis"}
	if err := f.st.CreateUser(ctx, member); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAPIVARAFLOW_TOKEN", f.key(t, member.ID, "bruno"))
	ctlFails(t, "administrator", "admin", "audit")
}
