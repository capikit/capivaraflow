package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleases(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/releases" {
			http.NotFound(w, r)
			return
		}
		calls++
		fmt.Fprint(w, `[
		 {"tag_name":"v1.1.0","name":"one one"},
		 {"tag_name":"v1.3.0-rc.1","prerelease":true},
		 {"tag_name":"v1.2.0","name":"one two"},
		 {"tag_name":"v9.0.0","draft":true},
		 {"tag_name":"nightly"},
		 {"tag_name":"v1.0.0"}]`)
	}))
	defer srv.Close()
	k := &Checker{Client: &Client{Repository: "o/r", API: srv.URL}}
	list, err := k.Releases(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range list {
		got = append(got, r.Version)
	}
	if strings.Join(got, " ") != "v1.2.0 v1.1.0 v1.0.0" {
		t.Fatalf("releases: %v", got)
	}
	if _, err := k.Releases(context.Background(), false); err != nil || calls != 1 {
		t.Fatalf("not cached: %d calls, %v", calls, err)
	}
	if _, err := k.Releases(context.Background(), true); err != nil || calls != 2 {
		t.Fatalf("force: %d calls, %v", calls, err)
	}
}

func TestIsServer(t *testing.T) {
	dir := t.TempDir()
	m := Machine{Executable: filepath.Join(dir, "home", "bin", "capi"), ServiceBinary: filepath.Join(dir, "opt", "bin", "capivaraflow"),
		Units: []string{filepath.Join(dir, "capivaraflow.service")}, DataDirs: []string{filepath.Join(dir, "data")}}
	if ok, why := m.IsServer(); ok {
		t.Fatalf("a laptop taken for a server: %s", why)
	}
	// the running binary is the service's
	s := m
	s.Executable = s.ServiceBinary
	if ok, _ := s.IsServer(); !ok {
		t.Error("the service's binary was not recognised")
	}
	// a unit is installed
	os.WriteFile(m.Units[0], []byte("[Unit]"), 0o644)
	if ok, why := m.IsServer(); !ok || !strings.Contains(why, "unit") {
		t.Errorf("unit: %v %s", ok, why)
	}
	os.Remove(m.Units[0])
	// a data_dir holds a database
	os.MkdirAll(m.DataDirs[0], 0o755)
	os.WriteFile(filepath.Join(m.DataDirs[0], "capivaraflow.db"), nil, 0o600)
	if ok, why := m.IsServer(); !ok || !strings.Contains(why, "database") {
		t.Errorf("data_dir: %v %s", ok, why)
	}
}
