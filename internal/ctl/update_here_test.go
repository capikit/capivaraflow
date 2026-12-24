package ctl

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The server of this machine is the one updated, whatever the current
// context is.
func TestUpdateThisServer(t *testing.T) {
	scratch(t)
	ctx := context.Background()
	other, here := newFakeServer(t, "v1.1.0"), newFakeServer(t, "v1.1.0")
	Save(Settings{Server: other.URL, Token: "lf_ok", Workspace: "w", Context: "prod"})
	if err := UpdateThisServer(ctx, "v1.2.0", true, false, time.Second); err == nil || !strings.Contains(err.Error(), "recover --install v1.2.0") {
		t.Errorf("no server to ask: %v", err)
	}
	if err := ListForThisServer(ctx, "json", false); err == nil || !strings.Contains(err.Error(), "--install latest") {
		t.Errorf("no server to list from: %v", err)
	}
	file := serverFiles()[0]
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("server: "+here.URL+"\ntoken: lf_ok\nworkspace: w\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := UpdateThisServer(ctx, "1.2.0", true, false, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if here.installed != "v1.2.0" || other.installed != "" {
		t.Errorf("updated here %q, the other %q", here.installed, other.installed)
	}
	if err := ListForThisServer(ctx, "json", false); err != nil {
		t.Error(err)
	}
	if os.Geteuid() != 0 {
		if err := os.Chmod(file, 0); err != nil {
			t.Fatal(err)
		}
		if err := UpdateThisServer(ctx, "", true, false, time.Second); err == nil || !strings.Contains(err.Error(), "sudo capi local update") {
			t.Errorf("a file of the administrator: %v", err)
		}
	}
}
