package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The address is put together here so that this file passes the check itself.
const at = "@"

func TestCheckPrivate(t *testing.T) {
	script, err := filepath.Abs("check-private.sh")
	if err != nil {
		t.Fatal(err)
	}
	support := "support" + at + "github.com"
	for _, c := range []struct {
		name, file, message string
		ok                  bool
	}{
		{"nothing private", "hello", "docs: hello", true},
		{"example data", "ana" + at + "example.com 203.0.113.10 /home/user", "docs: hello", true},
		{"Dependabot's signature", "hello", "ci: bump\n\nSigned-off-by: dependabot[bot] <" + support + ">", true},
		{"the same address elsewhere in a message", "hello", "ci: ask " + support, false},
		{"the same address signed by another", "hello", "ci: bump\n\nSigned-off-by: Ana <" + support + ">", false},
		{"the same address in a file", "Signed-off-by: dependabot[bot] <" + support + ">", "docs: hello", false},
		{"an address after an escaped null", `printf '\060\000'` + "\nana" + at + "shop.io", "docs: hello", false},
		{"another address beside the signature", "hello", "ci: ana" + at + "shop.io\n\nSigned-off-by: dependabot[bot] <" + support + ">", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			run := func(name string, args ...string) (string, error) {
				cmd := exec.Command(name, args...)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
				out, err := cmd.CombinedOutput()
				return string(out), err
			}
			commit := func(text, message string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(text+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				for _, args := range [][]string{{"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t" + at + "example.com", "commit", "-q", "-m", message}} {
					if out, err := run("git", args...); err != nil {
						t.Fatal(out, err)
					}
				}
			}
			if out, err := run("git", "init", "-q"); err != nil {
				t.Fatal(out, err)
			}
			commit("start", "start")
			commit(c.file, c.message)
			out, err := run("sh", script, "HEAD~1", "HEAD")
			if (err == nil) != c.ok || (!c.ok && !strings.Contains(out, "E-mail addresses")) {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}
