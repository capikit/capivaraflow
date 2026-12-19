package oci

import (
	"context"
	"errors"
	"testing"
)

// Tag must not take over a name others rely on: tagging makes the name the
// caller's alone, so a public or someone else's private name would lock
// every other workspace out of it.
func TestTagRefusesNamesInUse(t *testing.T) {
	ctx := context.Background()
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit("local/tools:latest", "ws-a", ImageConfig{}, nil); err != nil {
		t.Fatal(err)
	}
	public := newFakeRegistry(t, "", "open").image()
	if _, err := s.Ensure(ctx, public, Auth{Scope: "ws-b"}, false, nil); err != nil {
		t.Fatal(err)
	}
	private := newFakeRegistry(t, "ana", "secret").image()
	if _, err := s.Ensure(ctx, private, Auth{Username: "ana", Password: "right", Scope: "ws-b"}, false, nil); err != nil {
		t.Fatal(err)
	}
	mine := newFakeRegistry(t, "ana", "mine").image()
	if _, err := s.Ensure(ctx, mine, Auth{Username: "ana", Password: "right", Scope: "ws-a"}, false, nil); err != nil {
		t.Fatal(err)
	}
	for name, dst := range map[string]string{
		"public pulled name":            public,
		"another workspace's private":   private,
		"own private pull (registry's)": mine,
	} {
		err := s.Tag("local/tools:latest", dst, "ws-a")
		if !errors.Is(err, ErrNameInUse) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Others still get the public image.
	if !s.Allowed(public, "ws-c") {
		t.Error("the public name was taken over")
	}
	// A new name, then the same name again (own), are fine.
	if err := s.Tag("local/tools:latest", "local/mine:1", "ws-a"); err != nil {
		t.Fatalf("new name: %v", err)
	}
	if err := s.Tag("local/tools:latest", "local/mine:1", "ws-a"); err != nil {
		t.Fatalf("own name again: %v", err)
	}
	if err := s.Tag("local/tools:latest", "local/tools:latest", "ws-a"); err != nil {
		t.Fatalf("own built name: %v", err)
	}
	// A name stored with no record (imported) is not taken either.
	if _, err := s.Commit("local/shared:latest", "", ImageConfig{}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Tag("local/tools:latest", "local/shared:latest", "ws-a"); !errors.Is(err, ErrNameInUse) {
		t.Errorf("stored name with no record: %v", err)
	}
}
