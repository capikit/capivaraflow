// Package media keeps the pictures a workspace uploads for its apps: the
// file in data_dir/media/<workspace>/<id> and a record in the database.
//
// A picture is served to anyone who has its address, like on any picture
// host, because public apps show them to visitors: the id is 128 random bits,
// never a sequence. Only still picture formats a browser draws without
// running anything are accepted (PNG, JPEG, GIF, WebP), told by their first
// bytes and not by the name or type the sender gave: an SVG or an HTML file
// served from capivaraflow's own address would run scripts there.
package media

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"capivaraflow/internal/domain"
)

// Limits of the library.
const (
	MaxFileBytes      = 10 << 20  // one picture
	MaxWorkspaceBytes = 500 << 20 // all the pictures of a workspace
)

// Item is one uploaded picture.
type Item struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	Name        string    `json:"name"` // the file's name when it was sent
	Type        string    `json:"type"` // image/png, image/jpeg, image/gif, image/webp
	Size        int64     `json:"size"`
	URL         string    `json:"url"` // the address to use in an app
	CreatedBy   string    `json:"createdBy,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Path is where a picture is served, under /api/v1.
func Path(id string) string { return "/api/v1/media/" + id }

// Records is the part of the database the library uses.
type Records interface {
	MediaItems(ctx context.Context, workspaceID string) ([]Item, error)
	MediaItem(ctx context.Context, id string) (Item, error)
	MediaSize(ctx context.Context, workspaceID string) (int64, error)
	AddMedia(ctx context.Context, it Item) error
	DeleteMedia(ctx context.Context, workspaceID, id string) error
}

// Library stores and serves the pictures.
type Library struct {
	Dir     string // data_dir/media
	Records Records
}

var (
	idRe    = regexp.MustCompile(`^[0-9a-f]{32}$`)
	allowed = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}
)

// ValidID tells whether id has the shape of a picture's id.
func ValidID(id string) bool { return idRe.MatchString(id) }

// List returns a workspace's pictures, newest first.
func (l *Library) List(ctx context.Context, ws string) ([]Item, error) {
	items, err := l.Records.MediaItems(ctx, ws)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].URL = Path(items[i].ID)
	}
	return items, nil
}

// Add stores a picture read from r. name is what the sender called it.
func (l *Library) Add(ctx context.Context, ws, userID, name string, r io.Reader) (Item, error) {
	if !wsRe.MatchString(ws) {
		return Item{}, domain.ErrNotFound
	}
	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return Item{}, err
	}
	head = head[:n]
	typ := http.DetectContentType(head)
	if !allowed[typ] {
		return Item{}, domain.Invalid("file", "send a PNG, JPEG, GIF or WebP picture")
	}
	used, err := l.Records.MediaSize(ctx, ws)
	if err != nil {
		return Item{}, err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return Item{}, err
	}
	it := Item{ID: hex.EncodeToString(raw), WorkspaceID: ws, Name: cleanName(name), Type: typ, CreatedBy: userID, CreatedAt: time.Now().UTC()}
	dir := filepath.Join(l.Dir, ws)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Item{}, err
	}
	tmp, err := os.CreateTemp(dir, ".upload-")
	if err != nil {
		return Item{}, err
	}
	defer os.Remove(tmp.Name())
	// One byte past the limit tells a picture that is too large from one
	// that is exactly the limit.
	size, err := io.Copy(tmp, io.LimitReader(io.MultiReader(strings.NewReader(string(head)), r), MaxFileBytes+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Item{}, err
	}
	if size > MaxFileBytes {
		return Item{}, domain.Invalid("file", fmt.Sprintf("the picture is larger than %d MB", MaxFileBytes>>20))
	}
	if used+size > MaxWorkspaceBytes {
		return Item{}, domain.Invalid("file", fmt.Sprintf("the workspace's pictures would pass %d MB; delete some first", MaxWorkspaceBytes>>20))
	}
	it.Size = size
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return Item{}, err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, it.ID)); err != nil {
		return Item{}, err
	}
	if err := l.Records.AddMedia(ctx, it); err != nil {
		_ = os.Remove(filepath.Join(dir, it.ID))
		return Item{}, err
	}
	it.URL = Path(it.ID)
	return it, nil
}

// Open returns a picture's record and file. The caller closes the file.
func (l *Library) Open(ctx context.Context, id string) (Item, *os.File, error) {
	if !ValidID(id) {
		return Item{}, nil, domain.ErrNotFound
	}
	it, err := l.Records.MediaItem(ctx, id)
	if err != nil {
		return Item{}, nil, domain.ErrNotFound
	}
	f, err := os.Open(filepath.Join(l.Dir, it.WorkspaceID, it.ID))
	if err != nil {
		return Item{}, nil, domain.ErrNotFound
	}
	return it, f, nil
}

// Remove deletes one of a workspace's pictures.
func (l *Library) Remove(ctx context.Context, ws, id string) (Item, error) {
	if !ValidID(id) {
		return Item{}, domain.ErrNotFound
	}
	it, err := l.Records.MediaItem(ctx, id)
	if err != nil || it.WorkspaceID != ws {
		return Item{}, domain.ErrNotFound
	}
	if err := l.Records.DeleteMedia(ctx, ws, id); err != nil {
		return Item{}, err
	}
	_ = os.Remove(filepath.Join(l.Dir, ws, id))
	return it, nil
}

// DeleteWorkspace deletes the files of a workspace's pictures; their records
// go with the workspace's.
func (l *Library) DeleteWorkspace(ws string) error {
	if !wsRe.MatchString(ws) {
		return domain.ErrNotFound
	}
	return os.RemoveAll(filepath.Join(l.Dir, ws))
}

var (
	wsRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	nameRe = regexp.MustCompile(`[^\p{L}\p{N} ._()-]+`)
)

// cleanName keeps a readable file name: no folders, no control characters.
func cleanName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimSpace(nameRe.ReplaceAllString(name, "_"))
	if name == "" || name == "." || name == "/" {
		name = "picture"
	}
	if r := []rune(name); len(r) > 120 {
		name = string(r[len(r)-120:])
	}
	return name
}
