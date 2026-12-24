// Package modulestest gives tests a server's official modules without a
// network: a signed list of the modules in a folder.
package modulestest

import (
	"crypto/rand"
	"io/fs"
	"testing"

	"aead.dev/minisign"

	"capivaraflow/internal/modules"
)

// Offer makes m see the modules of tree as official, none installed.
func Offer(t testing.TB, m *modules.Manager, tree fs.FS) {
	t.Helper()
	pub, priv, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var l modules.Ledger
	if _, err := l.Note(tree, nil); err != nil {
		t.Fatal(err)
	}
	c, packages, err := modules.Pack(tree, nil, l)
	if err != nil {
		t.Fatal(err)
	}
	if packages[modules.CatalogFile], err = c.Sign(priv); err != nil {
		t.Fatal(err)
	}
	m.Source, m.Key = modules.MemSource(packages), pub
	if err := m.LoadAll(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// InstallAll offers the modules of tree and installs every one.
func InstallAll(t testing.TB, m *modules.Manager, tree fs.FS) {
	t.Helper()
	Offer(t, m, tree)
	for _, in := range m.List() {
		if _, err := m.InstallOfficial(t.Context(), in.Module); err != nil {
			t.Fatal(err)
		}
	}
}
