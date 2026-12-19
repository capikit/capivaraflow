package oci

import (
	"errors"
	"testing"
)

func TestTagChecksBothNamesCov(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit("local/tools:latest", "ws-a", ImageConfig{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Commit("local/other:latest", "ws-b", ImageConfig{}, nil); err != nil {
		t.Fatal(err)
	}
	// Another workspace's image cannot be given a name.
	if err := s.Tag("local/tools:latest", "local/copy:1", "ws-b"); !errors.Is(err, ErrNotYours) {
		t.Fatalf("someone else's source: %v", err)
	}
	// An image that is not here.
	if err := s.Tag("local/missing:latest", "local/copy:1", "ws-a"); err == nil {
		t.Fatal("a missing source")
	}
	// A name that cannot be parsed.
	if err := s.Tag("local/tools:latest", "Not A Name!", "ws-a"); err == nil {
		t.Fatal("a bad new name")
	}
	// A name another workspace built.
	if err := s.Tag("local/tools:latest", "local/other:latest", "ws-a"); !errors.Is(err, ErrNotYours) {
		t.Fatalf("over someone else's name: %v", err)
	}
	if err := s.Tag("local/tools:latest", "local/copy:1", "ws-a"); err != nil {
		t.Fatal(err)
	}
	if !s.Allowed("local/copy:1", "ws-a") || s.Allowed("local/copy:1", "ws-b") {
		t.Fatal("the new name belongs to the workspace that tagged it")
	}
	a, _ := s.Get("local/tools:latest")
	b, err := s.Get("local/copy:1")
	if err != nil || a.ID != b.ID {
		t.Fatalf("the new name is the same image: %v", err)
	}
}
