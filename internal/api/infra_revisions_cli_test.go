package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"capivaraflow/internal/container/containertest"
)

// `capi infra apps history` lists an application's revisions and
// `rollback` brings an older one back as a new revision, through the REST API.
func TestInfraCLIRevisions(t *testing.T) {
	infraCLIServer(t)
	file := filepath.Join(t.TempDir(), "web.yaml")
	write := func(extra string) {
		os.WriteFile(file, []byte("application: web\nimage: "+containertest.Image+"\nports: [{ target: 8080 }]\n"+extra), 0o644)
	}
	write("")
	mustCLI(t, "apply", "-f", file)
	mustCLI(t, "apps", "status", "web", "--wait", "--timeout", "30s")
	write("command: [/bin/app, serve, \"8080\"]\nprogress_deadline_seconds: 300\n")
	mustCLI(t, "apply", "-f", file)
	mustCLI(t, "apps", "status", "web", "--wait", "--timeout", "30s")
	// Scaling makes no revision.
	mustCLI(t, "apps", "scale", "web", "2")

	out := mustCLI(t, "apps", "history", "web")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "2*") || !strings.Contains(lines[1], "yaml") ||
		!strings.Contains(lines[1], "command") || !strings.HasPrefix(lines[2], "1 ") {
		t.Fatalf("history:\n%s", out)
	}
	if out := mustCLI(t, "apps", "status", "web"); !strings.Contains(out, "revision 2: ") {
		t.Fatalf("status:\n%s", out)
	}

	if _, err := infraCLI(t, "apps", "rollback", "web", "--to", "99"); err == nil {
		t.Fatal("rollback to a missing revision should fail")
	}
	if out := mustCLI(t, "apps", "rollback", "web", "--wait", "--timeout", "40s"); !strings.Contains(out, "now revision 3") {
		t.Fatalf("rollback:\n%s", out)
	}
	out = mustCLI(t, "apps", "history", "web")
	lines = strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "3*") || !strings.Contains(lines[1], "rollback") ||
		!strings.Contains(lines[1], "back to 1") || !strings.HasPrefix(lines[2], "2 ") {
		t.Fatalf("history after rollback:\n%s", out)
	}
	// The rollback kept the copies and the rollout settings, and brought
	// the command back.
	got := mustCLI(t, "apps", "get", "web")
	if strings.Contains(got, "command:") || !strings.Contains(got, "replicas: 2") || !strings.Contains(got, "progress_deadline_seconds: 300") {
		t.Fatalf("after rollback:\n%s", got)
	}
	if out := mustCLI(t, "apps", "history", "web", "-o", "json"); !strings.Contains(out, `"source": "rollback"`) {
		t.Fatalf("json:\n%s", out)
	}
}
