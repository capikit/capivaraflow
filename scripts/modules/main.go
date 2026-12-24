// Command modules prepares the official modules of the folder modules/ to be
// published.
//
//	go run ./scripts/modules note       # after changing one: records its new version
//	go run ./scripts/modules pack DIR   # the packages and the list, to be signed
//	go run ./scripts/modules dev DIR    # the same, signed with a key made now, to try them
package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"aead.dev/minisign"

	"capivaraflow/internal/modules"
)

// ListFile is the list before it is signed.
const ListFile = "catalog.json"

func main() {
	if err := run("modules", os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "modules:", err)
		os.Exit(1)
	}
}

func run(tree string, args []string) error {
	ledgerFile := filepath.Join(tree, "versions.json")
	var l modules.Ledger
	b, err := os.ReadFile(ledgerFile)
	if err == nil {
		err = json.Unmarshal(b, &l)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	switch {
	case len(args) == 1 && args[0] == "note":
		changed, err := l.Note(os.DirFS(tree))
		if err != nil || len(changed) == 0 {
			return err
		}
		if b, err = json.MarshalIndent(l, "", "  "); err != nil {
			return err
		}
		fmt.Printf("List %d: %s\n", l.Serial, strings.Join(changed, ", "))
		return os.WriteFile(ledgerFile, append(b, '\n'), 0o644)
	case len(args) == 2 && args[0] == "pack":
		c, err := pack(tree, l, args[1])
		if err != nil {
			return err
		}
		if b, err = json.Marshal(c); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(args[1], ListFile), b, 0o644)
	case len(args) == 2 && args[0] == "dev":
		return dev(tree, l, args[1])
	}
	return errors.New("use: modules note | modules pack DIR | modules dev DIR")
}

func pack(tree string, l modules.Ledger, dir string) (modules.Catalog, error) {
	c, packages, err := modules.Pack(os.DirFS(tree), l)
	if err != nil {
		return c, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return c, err
	}
	for name, b := range packages {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return c, err
		}
	}
	return c, nil
}

// dev signs with a key that exists only while it runs: a server takes these
// modules only when its configuration names that key's public half.
func dev(tree string, l modules.Ledger, dir string) error {
	if _, err := l.Note(os.DirFS(tree)); err != nil {
		return err
	}
	c, err := pack(tree, l, dir)
	if err != nil {
		return err
	}
	pub, priv, err := minisign.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	signed, err := c.Sign(priv)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, modules.CatalogFile), signed, 0o644); err != nil {
		return err
	}
	key := pub.String()
	full, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "key.pub"), []byte(key+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Printf("export CAPIVARAFLOW_MODULES_SOURCE=%s\nexport CAPIVARAFLOW_MODULES_PUBLIC_KEY=%s\n", full, key)
	return nil
}
