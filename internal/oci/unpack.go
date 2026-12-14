package oci

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Limits against hostile layers.
const (
	maxLayerFileSize = 16 << 30
	maxSymlinkDepth  = 40
)

// applyLayer unpacks one layer tar (optionally gzip) over root, honouring
// OCI whiteouts. Paths and links never escape root. When chown is false
// (rootless), ownership is not restored: the runtime maps the llmflow user to
// root inside the container, so files appear as root's.
func applyLayer(root string, r io.Reader, mediaType string, chown bool) error {
	return apply(root, r, mediaType, applyOpts{chown: chown})
}

// ApplyDiff unpacks a layer into its own empty directory for overlayfs:
// deletions become whiteouts and opaque directories are marked, instead of
// changing a flattened tree. lower finds a file in the layers below, for
// hard links to them.
func ApplyDiff(dir string, r io.Reader, mediaType string, chown bool, lower func(p string) (string, bool)) error {
	return apply(dir, r, mediaType, applyOpts{chown: chown, diff: true, lower: lower})
}

type applyOpts struct {
	chown bool
	diff  bool
	lower func(p string) (string, bool)
}

func apply(root string, r io.Reader, mediaType string, o applyOpts) error {
	chown := o.chown
	br, err := decompress(r, mediaType)
	if err != nil {
		return err
	}
	tr := tar.NewReader(br)
	written := map[string]bool{}
	var opaque []string
	type dirTime struct {
		path string
		hdr  *tar.Header
	}
	var dirs []dirTime
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read layer: %w", err)
		}
		name := path.Clean("/" + hdr.Name)
		if name == "/" {
			continue
		}
		dir, base := path.Split(name)
		if base == ".wh..wh..opq" {
			opaque = append(opaque, dir)
			continue
		}
		if strings.HasPrefix(base, ".wh.") {
			target, err := secureJoin(root, path.Join(dir, strings.TrimPrefix(base, ".wh.")))
			if err != nil {
				return err
			}
			if err := os.RemoveAll(target); err != nil {
				return err
			}
			if o.diff {
				if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
					return err
				}
				if err := mkWhiteout(target); err != nil {
					return fmt.Errorf("whiteout %s: %w", name, err)
				}
			}
			continue
		}
		parent, err := secureJoin(root, dir)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return err
		}
		target := filepath.Join(parent, base) // the last element itself is not followed
		written[name] = true
		mode := fs.FileMode(hdr.Mode) & (fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky)
		if !chown {
			mode &^= fs.ModeSetuid | fs.ModeSetgid
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if fi, err := os.Lstat(target); err == nil && !fi.IsDir() {
				_ = os.RemoveAll(target)
			}
			if err := os.Mkdir(target, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			dirs = append(dirs, dirTime{target, hdr})
			continue
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size > maxLayerFileSize {
				return fmt.Errorf("layer file %s is too large", name)
			}
			_ = os.RemoveAll(target)
			f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, io.LimitReader(tr, hdr.Size)); err != nil {
				f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			_ = os.RemoveAll(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
			if chown {
				_ = os.Lchown(target, hdr.Uid, hdr.Gid)
			}
			continue
		case tar.TypeLink:
			linked := path.Clean("/" + hdr.Linkname)
			src, err := secureJoin(root, linked)
			if err != nil {
				return err
			}
			_ = os.RemoveAll(target)
			if _, statErr := os.Lstat(src); statErr != nil && o.diff && o.lower != nil {
				// A link to a file of a lower layer: overlay cannot link
				// across layers, so this layer gets its own copy.
				if low, ok := o.lower(linked); ok {
					if err := copyFile(low, target); err != nil {
						return fmt.Errorf("hard link %s: %w", name, err)
					}
					continue
				}
			}
			if err := os.Link(src, target); err != nil {
				return fmt.Errorf("hard link %s: %w", name, err)
			}
			continue
		case tar.TypeChar, tar.TypeBlock, tar.TypeFifo:
			// Device nodes are provided by the runtime's /dev; FIFOs are rare.
			// Rootless processes cannot create devices, so they are skipped.
			if !chown || hdr.Typeflag != tar.TypeFifo {
				continue
			}
			_ = os.RemoveAll(target)
			if err := mkfifo(target, uint32(mode)); err != nil {
				return err
			}
		default:
			continue
		}
		if chown {
			_ = os.Lchown(target, hdr.Uid, hdr.Gid)
		}
		if err := os.Chmod(target, mode); err != nil {
			return err
		}
		_ = os.Chtimes(target, hdr.ModTime, hdr.ModTime)
	}
	// An opaque directory hides what lower layers put there, but keeps what
	// this layer wrote, whatever the order of the entries.
	for _, d := range opaque {
		if o.diff {
			dir, err := secureJoin(root, d)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			if err := markOpaque(dir); err != nil {
				return fmt.Errorf("opaque %s: %w", d, err)
			}
			continue
		}
		dir, err := secureJoin(root, d)
		if err != nil {
			return err
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !written[path.Join(d, e.Name())] {
				if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
					return err
				}
			}
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		d := dirs[i]
		mode := fs.FileMode(d.hdr.Mode) & (fs.ModePerm | fs.ModeSticky)
		if chown {
			_ = os.Lchown(d.path, d.hdr.Uid, d.hdr.Gid)
			mode |= fs.FileMode(d.hdr.Mode) & (fs.ModeSetgid)
		}
		// Keep directories writable by the owner so later layers can unpack.
		_ = os.Chmod(d.path, mode|0o700)
		_ = os.Chtimes(d.path, d.hdr.ModTime, d.hdr.ModTime)
	}
	_, _ = io.Copy(io.Discard, br)
	return nil
}

func decompress(r io.Reader, mediaType string) (io.Reader, error) {
	switch {
	case strings.HasSuffix(mediaType, "zstd"):
		return nil, fmt.Errorf("zstd-compressed layers are not supported yet")
	case strings.HasSuffix(mediaType, "gzip"), mediaType == "":
		// Sniff: some registries label uncompressed layers as gzip and vice versa.
	}
	buf := newPeekReader(r)
	head, _ := buf.peek(2)
	if len(head) == 2 && head[0] == 0x1f && head[1] == 0x8b {
		return gzip.NewReader(buf)
	}
	return buf, nil
}

// secureJoin resolves p inside root, following symlinks as if root were "/",
// so a layer can never write outside its root filesystem.
func secureJoin(root, p string) (string, error) {
	parts := strings.Split(path.Clean("/"+p), "/")
	cur := ""
	links := 0
	for i := 0; i < len(parts); i++ {
		part := parts[i]
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			cur = path.Dir(cur)
			if cur == "." || cur == "/" {
				cur = ""
			}
			continue
		}
		next := cur + "/" + part
		fi, err := os.Lstat(filepath.Join(root, next))
		if err != nil || fi.Mode()&fs.ModeSymlink == 0 {
			cur = next
			continue
		}
		links++
		if links > maxSymlinkDepth {
			return "", fmt.Errorf("too many symbolic links in %s", p)
		}
		target, err := os.Readlink(filepath.Join(root, next))
		if err != nil {
			return "", err
		}
		rest := parts[i+1:]
		if path.IsAbs(target) {
			cur = ""
		}
		parts = append(strings.Split(path.Clean(target), "/"), rest...)
		i = -1
	}
	return filepath.Join(root, filepath.FromSlash(cur)), nil
}

// peekReader lets decompress look at the first bytes.
type peekReader struct {
	r   io.Reader
	buf []byte
}

func newPeekReader(r io.Reader) *peekReader { return &peekReader{r: r} }

func (p *peekReader) peek(n int) ([]byte, error) {
	for len(p.buf) < n {
		b := make([]byte, n-len(p.buf))
		m, err := p.r.Read(b)
		p.buf = append(p.buf, b[:m]...)
		if err != nil {
			return p.buf, err
		}
	}
	return p.buf[:n], nil
}

func (p *peekReader) Read(b []byte) (int, error) {
	if len(p.buf) > 0 {
		n := copy(b, p.buf)
		p.buf = p.buf[n:]
		return n, nil
	}
	return p.r.Read(b)
}

// SecureJoin resolves p inside root without leaving it (see secureJoin).
func SecureJoin(root, p string) (string, error) { return secureJoin(root, p) }

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fi.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
