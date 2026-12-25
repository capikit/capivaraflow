package modules

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Source is where the list of official modules and their packages come from.
type Source interface {
	Get(ctx context.Context, name string) ([]byte, error)
}

// MemSource serves files held in memory.
type MemSource map[string][]byte

// Get answers a file by its name.
func (s MemSource) Get(_ context.Context, name string) ([]byte, error) {
	b, ok := s[name]
	if !ok {
		return nil, fmt.Errorf("%s: %w", name, os.ErrNotExist)
	}
	return b, nil
}

// webSource downloads them from an https address, through the outbound guard.
type webSource string

func (s webSource) Get(ctx context.Context, name string) ([]byte, error) {
	return download(ctx, string(s)+"/"+name)
}

// Folder is a folder of this machine with the same files, for a server
// without internet.
type Folder string

// Get reads a file of the folder.
func (s Folder) Get(_ context.Context, name string) ([]byte, error) {
	root, err := os.OpenRoot(string(s))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxArchive+1))
	if err == nil && len(b) > maxArchive {
		err = fmt.Errorf("%s is larger than %d MB", name, maxArchive>>20)
	}
	return b, err
}

// The official modules moved with the repository on 2026-12-25; a
// configuration may still name the earlier address.
const (
	officialSource = "https://github.com/capikit/capivaraflow/releases/download/modules"
	earlierSource  = "https://github.com/iagobragadasilva/capivaraflow/releases/download/modules"
)

// NewSource reads modules.source: an https address, a folder, or nothing
// (this server has no official modules).
func NewSource(where string) (Source, error) {
	where = strings.TrimSpace(where)
	switch {
	case where == "":
		return nil, nil
	case strings.HasPrefix(where, "https://"):
		where = strings.TrimRight(where, "/")
		if strings.EqualFold(where, earlierSource) {
			where = officialSource
		}
		return webSource(where), nil
	case filepath.IsAbs(where):
		return Folder(where), nil
	}
	return nil, fmt.Errorf("modules.source: %q is neither an https address nor the full path of a folder", where)
}
