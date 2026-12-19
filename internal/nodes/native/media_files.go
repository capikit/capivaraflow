package native

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"

	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
)

// Media steps (speech, pictures, videos) keep their files in a volume of the
// workspace instead of inside items: items and execution records then hold a
// small reference, {"volume","path","fileName","mimeType","size"}, and the
// bytes stay on the server's disk, where a job, another media step or an
// app's video block reads them.

// mediaMaxBytes caps a file a media step reads back into memory.
const mediaMaxBytes = 512 << 20

// cleanVolumePath makes a path relative to the volume's root and refuses
// one that climbs out of it.
func cleanVolumePath(p string) (string, error) {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	c := path.Clean("/" + p)
	if c == "/" || p == "" {
		return "", errors.New("set the path of the file in the volume")
	}
	return strings.TrimPrefix(c, "/"), nil
}

// volumeDir returns the host folder of a workspace volume, claiming the
// name for the workspace (a name another workspace owns is refused).
func volumeDir(c nodes.Context, volume string) (string, error) {
	volume = strings.TrimSpace(volume)
	if volume == "" {
		return "", errors.New("set the volume to keep the file in")
	}
	eng, err := c.Containers()
	if err != nil {
		return "", err
	}
	vols, ok := eng.(volumeDirs)
	if !ok {
		return "", errors.New("files in volumes need capivaraflow's built-in container engine")
	}
	refs, err := c.Volumes([]string{volume})
	if err != nil {
		return "", err
	}
	return vols.EnsureVolume(refs[volume])
}

// writeVolumeFile saves data at a path of a volume and returns the
// reference that steps pass on.
func writeVolumeFile(c nodes.Context, volume, p string, data []byte, mimeType string) (map[string]any, error) {
	rel, err := cleanVolumePath(p)
	if err != nil {
		return nil, err
	}
	dir, err := volumeDir(c, volume)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if d := path.Dir(rel); d != "." {
		if err := root.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	if err := root.WriteFile(rel, data, 0o644); err != nil {
		return nil, err
	}
	return fileRef(volume, rel, mimeType, int64(len(data))), nil
}

func fileRef(volume, rel, mimeType string, size int64) map[string]any {
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return map[string]any{"volume": volume, "path": rel, "fileName": path.Base(rel), "mimeType": mimeType, "size": size}
}

// readMediaFile returns the bytes of a file given as a volume reference
// ({"volume","path"}), a file object ({"data": Base64}) or a path string
// in the step's own volume.
func readMediaFile(c nodes.Context, v any, volume string) ([]byte, string, error) {
	switch x := v.(type) {
	case map[string]any:
		if _, has := x["data"]; has {
			b, name, _, err := core.ReadFile(x)
			return b, name, err
		}
		vol, _ := x["volume"].(string)
		p, _ := x["path"].(string)
		if vol == "" {
			vol = volume
		}
		return readVolumeFile(c, vol, p)
	case string:
		if x == "" {
			return nil, "", errors.New("empty file")
		}
		return readVolumeFile(c, volume, x)
	case nil:
		return nil, "", errors.New("no file given")
	}
	return nil, "", fmt.Errorf("not a file: expected a volume reference {volume, path} or a file object")
}

func readVolumeFile(c nodes.Context, volume, p string) ([]byte, string, error) {
	rel, err := cleanVolumePath(p)
	if err != nil {
		return nil, "", err
	}
	dir, err := volumeDir(c, volume)
	if err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	f, err := root.Open(rel)
	if err != nil {
		return nil, "", fmt.Errorf("file %s is not in volume %s", rel, volume)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, mediaMaxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(b) > mediaMaxBytes {
		return nil, "", fmt.Errorf("file %s is larger than %d MB", rel, mediaMaxBytes>>20)
	}
	return b, path.Base(rel), nil
}

// sniff names the type of a file from its first bytes.
func sniff(b []byte) string {
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WAVE" {
		return "audio/wav"
	}
	if len(b) >= 3 && (string(b[:3]) == "ID3" || (b[0] == 0xff && b[1]&0xe0 == 0xe0)) {
		return "audio/mpeg"
	}
	return http.DetectContentType(b)
}
