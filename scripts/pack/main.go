// Command pack compresses files the binary embeds: each FILE becomes FILE.gz,
// in place of the original. In a folder it takes the text files worth it
// (images and fonts are compressed already).
//
//	go run ./scripts/pack internal/ui/web/build
//
// Go does it, not the machine's gzip, so everyone building a version gets the
// same bytes (scripts/sign-release.sh depends on it).
package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

var text = map[string]bool{".js": true, ".css": true, ".html": true, ".json": true, ".svg": true, ".webmanifest": true, ".txt": true}

func main() {
	for _, p := range os.Args[1:] {
		if err := pack(p); err != nil {
			fmt.Fprintln(os.Stderr, "pack:", err)
			os.Exit(1)
		}
	}
}

func pack(root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || (p != root && !text[filepath.Ext(p)]) {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var out bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&out, gzip.BestCompression)
		if _, err = zw.Write(raw); err == nil {
			err = zw.Close()
		}
		if err != nil || out.Len() >= len(raw) {
			return err
		}
		if err := os.WriteFile(p+".gz", out.Bytes(), 0o644); err != nil {
			return err
		}
		return os.Remove(p)
	})
}
