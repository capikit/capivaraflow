package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// An update keeps the binary it replaces, and Rollback puts it back.
func TestInstallKeepsPreviousAndRollsBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the binary")
	}
	srv := fakeRelease(t, "v1.2.0", false)
	c := &Client{Repository: "o/r", API: srv.URL, Download: srv.URL}
	target := filepath.Join(t.TempDir(), "capivaraflow")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := c.Install(context.Background(), "v1.2.0", target); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); !strings.Contains(string(b), "v1.2.0") {
		t.Fatalf("target is not the new release: %q", b)
	}
	if err := Rollback(target); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Fatalf("after rollback: %q", b)
	}
	if err := Rollback(target); err == nil {
		t.Fatal("a second rollback has nothing to put back and must say so")
	}
}

func TestWaitHealthy(t *testing.T) {
	version := "v1.1.0"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"status":"ok","version":%q}`, version)
	}))
	defer srv.Close()
	ctx := context.Background()
	// the old version still answering is not the update having worked
	if err := WaitHealthy(ctx, srv.Client(), srv.URL, "v1.2.0", 3*time.Second); err == nil {
		t.Fatal("accepted a server that reports another version")
	}
	version = "1.2.0" // with or without the v
	if err := WaitHealthy(ctx, srv.Client(), srv.URL, "v1.2.0", 5*time.Second); err != nil {
		t.Fatal(err)
	}
}

// The result reaches the app's status, and a symlink planted in the service
// user's folder is replaced, not followed.
func TestResult(t *testing.T) {
	dir := t.TempDir()
	req := filepath.Join(dir, "request")
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(victim, ResultFile(req)); err != nil {
			t.Fatal(err)
		}
	}
	want := Result{Version: "v1.2.0", From: "v1.1.0", Error: "did not come up", RolledBack: true, At: time.Now()}
	if err := WriteResult(req, want); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Fatalf("wrote through a symlink: %q", b)
	}
	k := &Checker{Client: &Client{}, Current: "v1.1.0", RequestFile: req}
	k.checked = time.Now()
	got := k.Status(context.Background(), false).Last
	if got == nil || got.Version != "v1.2.0" || got.OK || !got.RolledBack || got.Error == "" {
		t.Fatalf("status.last = %+v", got)
	}
}
