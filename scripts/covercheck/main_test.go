package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDiff(t *testing.T) {
	d := `diff --git a/internal/x/a.go b/internal/x/a.go
--- a/internal/x/a.go
+++ b/internal/x/a.go
@@ -3,0 +4,2 @@ func A() {
+	x := 1
+	_ = x
@@ -10 +12 @@
-	old()
+	new()
diff --git a/internal/x/a_test.go b/internal/x/a_test.go
--- a/internal/x/a_test.go
+++ b/internal/x/a_test.go
@@ -1 +1 @@
+	test
diff --git a/internal/x/gone.go b/internal/x/gone.go
--- a/internal/x/gone.go
+++ /dev/null
@@ -1,2 +0,0 @@
-package x
`
	got := parseDiff(d)
	want := map[int]bool{4: true, 5: true, 12: true}
	if len(got) != 1 || len(got["internal/x/a.go"]) != 3 {
		t.Fatalf("%v", got)
	}
	for l := range want {
		if !got["internal/x/a.go"][l] {
			t.Fatalf("line %d missing: %v", l, got)
		}
	}
}

func TestProfileAndSums(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "cover.out")
	prof := "mode: set\n" +
		"capivaraflow/internal/x/a.go:3.10,6.2 2 1\n" +
		"capivaraflow/internal/x/a.go:8.2,9.3 1 0\n" +
		"capivaraflow/internal/x/a.go:8.2,9.3 1 1\n" + // the same block from another test binary
		"capivaraflow/internal/x/a.go:11.2,13.3 3 0\n"
	if err := os.WriteFile(p, []byte(prof), 0o600); err != nil {
		t.Fatal(err)
	}
	blocks, err := readProfile(p, "capivaraflow")
	if err != nil || len(blocks) != 3 || blocks[0].file != "internal/x/a.go" || !blocks[1].covered {
		t.Fatalf("%v %+v", err, blocks)
	}
	if cov, all := sumStmts(blocks, nil); cov != 3 || all != 6 {
		t.Fatalf("total %d/%d", cov, all)
	}
	changed := map[string]map[int]bool{"internal/x/a.go": {4: true, 12: true}}
	if cov, all := sumStmts(blocks, changed); cov != 2 || all != 5 {
		t.Fatalf("changed %d/%d", cov, all)
	}
	if u := uncovered(blocks, changed); len(u) != 1 || u[0] != "internal/x/a.go:11-13" {
		t.Fatalf("%v", u)
	}
	if percent(0, 0) != 100 || percent(1, 4) != 25 {
		t.Fatal("percent")
	}
}

func TestModulePath(t *testing.T) {
	p := filepath.Join(t.TempDir(), "go.mod")
	_ = os.WriteFile(p, []byte("module example.test/m\n\ngo 1.25\n"), 0o600)
	if m, err := modulePath(p); err != nil || m != "example.test/m" {
		t.Fatal(m, err)
	}
	_ = os.WriteFile(p, []byte("go 1.25\n"), 0o600)
	if _, err := modulePath(p); err == nil {
		t.Fatal("no module accepted")
	}
}

// run against a throwaway repository: a change whose new lines are covered
// passes, one with an uncovered new block fails, and so does a total below
// the baseline.
func TestRun(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.test"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(name, s string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(name), 0o755)
		if err := os.WriteFile(name, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module m\n\ngo 1.25\n")
	write("x/a.go", "package x\n\nfunc A() int {\n\treturn 1\n}\n")
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	write("x/a.go", "package x\n\nfunc A() int {\n\treturn 1\n}\n\nfunc B(v int) int {\n\tif v > 0 {\n\t\treturn v\n\t}\n\treturn 0\n}\n")
	git("commit", "-q", "-am", "change")

	check := func(profile, baseline string, want int, wantText string) {
		t.Helper()
		write("cover.out", "mode: set\n"+profile)
		write(".coverage-baseline", baseline)
		var out strings.Builder
		if got := run([]string{"-base", "main~1"}, &out); got != want || !strings.Contains(out.String(), wantText) {
			t.Fatalf("exit %d (want %d):\n%s", got, want, out.String())
		}
	}
	all := "m/x/a.go:3.14,5.2 1 1\nm/x/a.go:7.20,8.11 1 1\nm/x/a.go:8.11,10.3 1 1\nm/x/a.go:11.2,11.10 1 1\n"
	check(all, "50\n", 0, "changed code: 100.0% of 3 statements")
	check(all, "50\n", 0, "raise .coverage-baseline to 100.0")
	missing := strings.Replace(all, "8.11,10.3 1 1", "8.11,10.3 1 0", 1)
	check(missing, "50\n", 1, "x/a.go:8-10")
	check(all, "100.5\n", 1, "fell below the baseline")
	check(all, "oops\n", 2, ".coverage-baseline")

	var out strings.Builder
	if run([]string{"-profile", "missing.out"}, &out) != 2 || run([]string{"-nope"}, &out) != 2 {
		t.Fatal("bad input must exit 2")
	}
	if run([]string{"-base", "no-such-rev"}, &out) != 2 {
		t.Fatal("a bad base must exit 2")
	}
	_ = os.Remove(".coverage-baseline")
	write("cover.out", "mode: set\n")
	out.Reset()
	if run(nil, &out) != 0 || !strings.Contains(out.String(), "no .coverage-baseline") {
		t.Fatal(out.String())
	}
	write("x/b.go", "package x\n")
	git("add", ".")
	git("commit", "-q", "-m", "empty")
	out.Reset()
	if run([]string{"-base", "HEAD~1"}, &out) != 0 || !strings.Contains(out.String(), "no statements to cover") {
		t.Fatal(out.String())
	}
	_ = os.Remove("go.mod")
	if run(nil, &out) != 2 {
		t.Fatal("no go.mod must exit 2")
	}
}
