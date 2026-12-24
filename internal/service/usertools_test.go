package service

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// A server fresh from its image has no list of packages: the installer gets
// one and tries again.
func TestInstallUserTools(t *testing.T) {
	var ran []string
	refreshed := false
	needsList := func(args ...string) error {
		ran = append(ran, strings.Join(args[:2], " "))
		if args[1] == "update" {
			refreshed = true
			return errors.New("one of the lists could not be read")
		}
		if !refreshed {
			return errors.New("unable to locate package uidmap")
		}
		return nil
	}
	apt := func(name string) bool { return name == "apt-get" }
	if !installUserTools(apt, needsList) {
		t.Error("not installed after the list was updated")
	}
	if want := []string{"apt-get install", "apt-get update", "apt-get install"}; !slices.Equal(ran, want) {
		t.Errorf("ran %q, want %q", ran, want)
	}
	ran = nil
	if !installUserTools(apt, needsList) || len(ran) != 1 {
		t.Errorf("a list that is there is not updated again: %q", ran)
	}
	if installUserTools(func(string) bool { return false }, needsList) {
		t.Error("installed without a package manager")
	}
	if installUserTools(apt, func(...string) error { return errors.New("no network") }) {
		t.Error("said it was installed")
	}
}
