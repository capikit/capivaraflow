package runconfig

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// A file from a secret's key is checked like a variable from one.
func TestCheckFilesFromKeysCov(t *testing.T) {
	r, _, _ := setup(t)
	ctx := context.Background()
	ok := Config{Files: []domain.ConfigFile{{Path: "/run/secrets/db", Secret: "main-db", Key: "password"}, {Path: "/etc/a", Content: "x"}}}
	if err := r.Check(ctx, "ws", ok); err != nil {
		t.Fatal(err)
	}
	bad := Config{Files: []domain.ConfigFile{{Path: "/run/secrets/db", Secret: "main-db", Key: "nope"}}}
	err := r.Check(ctx, "ws", bad)
	if err == nil || !strings.Contains(err.Error(), `no key "nope"`) || strings.Contains(err.Error(), secret) {
		t.Fatalf("missing key: %v", err)
	}
}
