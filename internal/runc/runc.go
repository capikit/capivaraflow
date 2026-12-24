// Package runc carries the official runc binary, which isolates the
// containers of the built-in engine, inside capivaraflow's own: nothing has to
// be installed on the server. scripts/fetch-runc.sh puts the pinned version
// (VERSION, SHA256SUMS) in bin/ before a build.
package runc

import (
	"compress/gzip"
	"crypto/sha256"
	_ "embed" // VERSION and SHA256SUMS
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed VERSION
var version string

//go:embed SHA256SUMS
var sums string

// Version is the runc release that comes with this build.
func Version() string { return strings.TrimSpace(version) }

// ErrMissing: this build carries no runc.
var ErrMissing = errors.New("this build comes without runc for " + runtime.GOARCH + " (run `make runc` before building)")

// name is the binary's file name in SHA256SUMS and bin/.
func name() string { return "runc." + runtime.GOARCH }

// wanted is the sum the binary of this machine must have.
func wanted() (string, error) {
	for _, l := range strings.Split(sums, "\n") {
		if f := strings.Fields(l); len(f) == 2 && f[1] == name() {
			return f[0], nil
		}
	}
	return "", ErrMissing
}

// Install puts the binary under dir and returns its path. Each version has a
// folder of its own, named by its content, so a container started with an
// older one keeps it. A file already there is checked, and written again when
// it is not what it should be. The file appears complete or not at all.
func Install(dir string) (string, error) { return install(dir, binary) }

func install(dir string, from fs.FS) (string, error) {
	sum, err := wanted()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, sum[:16], "runc")
	if got, err := fileSum(path); err == nil && got == sum {
		return path, nil
	}
	raw, err := unpack(from)
	if err != nil {
		return "", err
	}
	if h := sha256.Sum256(raw); hex.EncodeToString(h[:]) != sum {
		return "", fmt.Errorf("the runc of this build is not the official %s", Version())
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "new-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(raw)
	if err == nil {
		err = tmp.Chmod(0o755)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	return path, os.Rename(tmp.Name(), path)
}

// unpack reads the binary, which the build keeps compressed.
func unpack(from fs.FS) ([]byte, error) {
	f, err := from.Open("bin/" + name() + ".gz")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrMissing
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("the runc of this build: %w", err)
	}
	return io.ReadAll(zr)
}

// Prune removes the versions under dir that are not in use.
func Prune(dir string, used map[string]bool) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if d := filepath.Join(dir, e.Name()); e.IsDir() && !used[filepath.Join(d, "runc")] {
			_ = os.RemoveAll(d)
		}
	}
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
