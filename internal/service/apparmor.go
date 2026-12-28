package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Ubuntu 23.10 and later let a program make user namespaces, which the
// built-in container engine needs, only when an AppArmor profile names it. The
// files are variables for the tests.
var (
	profiles   = "/etc/apparmor.d"
	restricted = "/proc/sys/kernel/apparmor_restrict_unprivileged_userns"
)

// profileOf is the AppArmor profile of the program at bin, and where it goes:
// the server's own, or one per program of a try-out.
func (l Layout) profileOf(bin string) (string, []byte, error) {
	if bin == l.Bin() {
		return AppArmor, l.AppArmorFile(), nil
	}
	if !filepath.IsAbs(bin) || strings.ContainsAny(bin, "\"\\\n*?[]{}^@,") {
		return "", nil, fmt.Errorf("an AppArmor profile cannot name %q: move the program to a folder with a plain name", bin)
	}
	name := strings.ReplaceAll(strings.Trim(bin, "/"), "/", ".")
	return filepath.Join(profiles, name), render(tryOutTmpl, struct{ Name, Bin string }{"capivaraflow." + name, bin}), nil
}

// AllowContainers lets the program at bin run containers on a system that
// keeps a list of the ones that may.
func (l Layout) AllowContainers(ctx context.Context, bin string, out io.Writer) error {
	if !exists(restricted) {
		fmt.Fprintln(out, "This system keeps no list of the programs that may run containers: there is nothing to allow.")
		return nil
	}
	if _, err := exec.LookPath("apparmor_parser"); err != nil {
		return errors.New("apparmor_parser was not found: install the package apparmor")
	}
	file, body, err := l.profileOf(bin)
	if err != nil {
		return err
	}
	if _, err := WriteIfChanged(file, body, 0o644); err != nil {
		return err
	}
	if err := run(ctx, "apparmor_parser", "-r", file); err != nil {
		return fmt.Errorf("load the profile %s: %w", file, err)
	}
	fmt.Fprintf(out, "%s may run containers now (%s).\nIf capivaraflow is running, stop it and start it again.\n", bin, file)
	return nil
}

// DenyContainers takes back what AllowContainers did.
func (l Layout) DenyContainers(ctx context.Context, bin string, out io.Writer) error {
	if bin == l.Bin() && l.Installed() {
		return errors.New("the server installed here needs it; it goes with the server: sudo capi local uninstall")
	}
	file, _, err := l.profileOf(bin)
	if err != nil {
		return err
	}
	if !exists(file) {
		fmt.Fprintf(out, "%s was not on the list.\n", bin)
		return nil
	}
	if err := run(ctx, "apparmor_parser", "-R", file); err != nil {
		return fmt.Errorf("unload the profile %s: %w", file, err)
	}
	if err := os.Remove(file); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s is off the list (%s was removed).\n", bin, file)
	return nil
}
