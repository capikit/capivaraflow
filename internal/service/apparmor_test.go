package service

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// apparmor stands in for the system's: a list, a folder of profiles and a
// parser that notes what it was asked and fails while a file "broken" is there.
func apparmor(t *testing.T) (asked func() string, broken string) {
	t.Helper()
	dir := t.TempDir()
	oldProfiles, oldRestricted := profiles, restricted
	t.Cleanup(func() { profiles, restricted = oldProfiles, oldRestricted })
	profiles, restricted = filepath.Join(dir, "apparmor.d"), filepath.Join(dir, "restrict")
	broken = filepath.Join(dir, "broken")
	log := filepath.Join(dir, "asked")
	parser := "#!/bin/sh\nif [ -f '" + broken + "' ]; then echo refused >&2; exit 1; fi\necho \"$@\" >> '" + log + "'\n"
	for name, body := range map[string]string{"restrict": "1\n", "bin/apparmor_parser": parser} {
		f := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(profiles, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(dir, "bin")+":/usr/bin:/bin")
	return func() string { b, _ := os.ReadFile(log); return string(b) }, broken
}

// A capi installed for one person goes on the system's list of the programs
// that may run containers, and comes off it.
func TestAllowContainers(t *testing.T) {
	asked, broken := apparmor(t)
	const bin = "/home/user/.capivaraflow/bin/capi"
	file := filepath.Join(profiles, "home.user..capivaraflow.bin.capi")
	var out bytes.Buffer
	if err := Default.DenyContainers(t.Context(), bin, &out); err != nil || !strings.Contains(out.String(), "was not on the list") {
		t.Fatalf("taking off what is not on it: %v %s", err, out.String())
	}
	if err := Default.AllowContainers(t.Context(), bin, &out); err != nil || !strings.Contains(out.String(), bin+" may run containers now") {
		t.Fatalf("%v %s", err, out.String())
	}
	body, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(body), `profile "capivaraflow.home.user..capivaraflow.bin.capi" "`+bin+`" flags=(unconfined) {`) || !strings.Contains(string(body), "userns,") {
		t.Fatalf("the profile: %v\n%s", err, body)
	}
	if asked() != "-r "+file+"\n" {
		t.Errorf("the parser was asked %q", asked())
	}
	if err := os.WriteFile(broken, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Default.AllowContainers(t.Context(), bin, &out); err == nil || !strings.Contains(err.Error(), file) {
		t.Errorf("a profile that does not load: %v", err)
	}
	if err := Default.DenyContainers(t.Context(), bin, &out); err == nil || !exists(file) {
		t.Errorf("a profile that cannot be unloaded: %v", err)
	}
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	if err := Default.DenyContainers(t.Context(), bin, &out); err != nil || exists(file) || !strings.HasSuffix(asked(), "-R "+file+"\n") {
		t.Errorf("taking it off: %v, asked %q", err, asked())
	}
}

func TestAllowContainersSaysWhyNot(t *testing.T) {
	apparmor(t)
	var out bytes.Buffer
	for _, bin := range []string{"capi", `/home/user/a "b"/capi`, "/srv/{a,b}/capi"} {
		if err := Default.AllowContainers(t.Context(), bin, &out); err == nil || !strings.Contains(err.Error(), "a plain name") {
			t.Errorf("%s: %v", bin, err)
		}
		if err := Default.DenyContainers(t.Context(), bin, &out); err == nil {
			t.Errorf("%s taken off", bin)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if err := Default.AllowContainers(t.Context(), "/srv/capi", &out); err == nil || !strings.Contains(err.Error(), "install the package apparmor") {
		t.Errorf("no parser: %v", err)
	}
	restricted = filepath.Join(t.TempDir(), "none")
	if err := Default.AllowContainers(t.Context(), "/srv/capi", &out); err != nil || !strings.Contains(out.String(), "there is nothing to allow") {
		t.Errorf("a system without a list: %v %s", err, out.String())
	}
	// The installed server has its own file, which goes with the server.
	file, body, err := Default.profileOf(Default.Bin())
	if err != nil || file != AppArmor || !bytes.Equal(body, Default.AppArmorFile()) {
		t.Errorf("the server's profile: %s %v", file, err)
	}
	here := Default
	here.Units = t.TempDir()
	if err := os.WriteFile(here.Unit(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := here.DenyContainers(t.Context(), here.Bin(), &out); err == nil || !strings.Contains(err.Error(), "uninstall") {
		t.Errorf("the server's program came off the list: %v", err)
	}
}

// The real parser reads the profiles, where there is one.
func TestProfilesAreWellWritten(t *testing.T) {
	parser, err := exec.LookPath("apparmor_parser")
	if err != nil {
		parser = "/usr/sbin/apparmor_parser"
	}
	if !exists(parser) || !exists("/etc/apparmor.d/abi/4.0") {
		t.Skip("no AppArmor 4 here")
	}
	for _, bin := range []string{Default.Bin(), "/home/user/my programs/capi"} {
		_, body, err := Default.profileOf(bin)
		if err != nil {
			t.Fatal(err)
		}
		f := filepath.Join(t.TempDir(), "profile")
		if err := os.WriteFile(f, body, 0o600); err != nil {
			t.Fatal(err)
		}
		// Read only: not loaded, not kept.
		if out, err := exec.Command(parser, "--skip-kernel-load", "--skip-cache", f).CombinedOutput(); err != nil {
			t.Errorf("%s: %v %s\n%s", bin, err, out, body)
		}
	}
}
