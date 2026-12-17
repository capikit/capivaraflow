package ctl

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// Files of volumes: `capi infra volumes files`, `cp` and `rm VOLUME:PATH`,
// through GET/PUT/DELETE /workspaces/{ws}/volumes/{vol}/files.

type volumeEntry struct {
	Name    string    `json:"name"`
	Dir     bool      `json:"dir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// volumeNameRe is what the built-in engine accepts as a volume name.
var volumeNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

// volumeRef is a path in a volume, VOLUME:PATH.
type volumeRef struct {
	Volume, Path string
}

// parseVolumeRef reads VOLUME:PATH. A leading / of the path is the
// volume's root ("assets:/a" is "assets:a"). Local paths that hold a colon
// can be written ./name:x.
func parseVolumeRef(s string) (volumeRef, bool) {
	i := strings.IndexByte(s, ':')
	if i <= 0 || !volumeNameRe.MatchString(s[:i]) {
		return volumeRef{}, false
	}
	// C:\dir or C:/dir on Windows is a local path.
	if i == 1 && len(s) > 2 && (s[2] == '\\' || s[2] == '/') {
		return volumeRef{}, false
	}
	return volumeRef{Volume: s[:i], Path: strings.Trim(s[i+1:], "/")}, true
}

func (r volumeRef) String() string { return r.Volume + ":" + r.Path }

func volumeFilesPath(c *Client, vol, suffix, p string, extra url.Values) string {
	q := url.Values{}
	for k, v := range extra {
		q[k] = v
	}
	q.Set("path", p)
	return c.ws("/volumes/" + url.PathEscape(vol) + "/files" + suffix + "?" + q.Encode())
}

func sizeHuman(n int64) string {
	if n < 1<<10 {
		return fmt.Sprintf("%d B", n)
	}
	return bytesHuman(n)
}

// listVolumeDir lists a folder of a volume.
func listVolumeDir(ctx context.Context, c *Client, vol, dir string) ([]volumeEntry, error) {
	var list []volumeEntry
	err := c.Do(ctx, "GET", volumeFilesPath(c, vol, "", dir, nil), nil, &list)
	return list, err
}

// isVolumeDir says whether a path of a volume is a folder; false when it is
// a file or does not exist.
func isVolumeDir(ctx context.Context, c *Client, ref volumeRef) (bool, error) {
	_, err := listVolumeDir(ctx, c, ref.Volume, ref.Path)
	if err == nil {
		return true, nil
	}
	var ae *APIError
	if errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusBadRequest) {
		return false, nil
	}
	return false, err
}

func volumeFilesCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "files VOLUME [DIR]",
		Short: "List the files in a folder of a volume",
		Long: `List the files and folders in a folder of a volume (its root when DIR is not
given): folders first, with size and when they last changed. Needs the
built-in container engine.`,
		Example: `  capi infra volumes files assets
  capi infra volumes files renders out/2026 -o json`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			dir := ""
			if len(args) == 2 {
				dir = strings.Trim(args[1], "/")
			}
			list, err := listVolumeDir(cmd.Context(), c, args[0], dir)
			if err != nil {
				return err
			}
			return render(output, list, func(t *table) {
				t.head("NAME", "SIZE", "MODIFIED")
				for _, e := range list {
					name, size := e.Name, sizeHuman(e.Size)
					if e.Dir {
						name, size = name+"/", "-"
					}
					t.row(name, size, e.ModTime.Local().Format("2006-01-02 15:04"))
				}
			})
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "table", "table, json or yaml")
	return cmd
}

func volumeCpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "cp SRC DST",
		Short: "Copy files into a volume or out of it (folders included)",
		Long: `Copy a file or a folder between this machine and a volume. One side is a
path here, the other VOLUME:PATH (VOLUME: alone is the volume's root).

Like cp -r: when DST is an existing folder (or ends with /), SRC goes inside
it under its own name; otherwise SRC is copied as DST. Uploading makes the
volume and the missing folders, and replaces files that are already there.
Each file may be up to the server's upload limit
(containers.volume_upload_max_mb, 512 MB by default). Downloading a file to -
writes it to standard output. Needs the built-in container engine.`,
		Example: `  capi infra volumes cp ./hero.yaml assets:chars/hero.yaml
  capi infra volumes cp ./backgrounds assets:
  capi infra volumes cp ./sfx assets:audio/
  capi infra volumes cp renders:out/final.mp4 .
  capi infra volumes cp renders:out ./renders
  capi infra volumes cp renders:log.txt -`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			src, srcRemote := parseVolumeRef(args[0])
			dst, dstRemote := parseVolumeRef(args[1])
			if srcRemote == dstRemote {
				return errors.New("one side must be a path here and the other VOLUME:PATH")
			}
			c, err := connect()
			if err != nil {
				return err
			}
			if dstRemote {
				return uploadToVolume(cmd.Context(), c, args[0], dst, strings.HasSuffix(args[1], "/"))
			}
			return downloadFromVolume(cmd.Context(), c, src, args[1])
		},
	}
}

// uploadToVolume copies a local file or folder to a volume.
func uploadToVolume(ctx context.Context, c *Client, local string, dst volumeRef, into bool) error {
	fi, err := os.Stat(local)
	if err != nil {
		return err
	}
	if !into {
		if into, err = isVolumeDir(ctx, c, dst); err != nil {
			return err
		}
	}
	if dst.Path == "" {
		into = true
	}
	base := filepath.Base(filepath.Clean(local))
	target := dst.Path
	if into {
		target = path.Join(dst.Path, base)
	}
	if !fi.IsDir() {
		return uploadVolumeFile(ctx, c, local, volumeRef{dst.Volume, target})
	}
	count := 0
	err = filepath.WalkDir(local, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil // folders are made with their files; links are skipped
		}
		rel, err := filepath.Rel(local, p)
		if err != nil {
			return err
		}
		count++
		return uploadVolumeFile(ctx, c, p, volumeRef{dst.Volume, path.Join(target, filepath.ToSlash(rel))})
	})
	if err == nil && count == 0 {
		fmt.Println("no files in", local)
	}
	return err
}

func uploadVolumeFile(ctx context.Context, c *Client, local string, dst volumeRef) error {
	f, err := os.Open(local)
	if err != nil {
		return err
	}
	defer f.Close()
	resp, err := c.Stream(ctx, "PUT", volumeFilesPath(c, dst.Volume, "/content", dst.Path, nil), f, "application/octet-stream")
	if err != nil {
		return fmt.Errorf("%s: %w", local, err)
	}
	resp.Body.Close()
	fmt.Println(local, "->", dst)
	return nil
}

// downloadFromVolume copies a file or folder of a volume here.
func downloadFromVolume(ctx context.Context, c *Client, src volumeRef, local string) error {
	dir, err := isVolumeDir(ctx, c, src)
	if err != nil {
		return err
	}
	if !dir && src.Path == "" {
		return fmt.Errorf("volume %s not found", src.Volume)
	}
	if !dir && local == "-" {
		return downloadVolumeFile(ctx, c, src, "", os.Stdout)
	}
	if local == "-" {
		return errors.New("only a file can be written to standard output")
	}
	target := local
	if fi, err := os.Stat(local); err == nil && fi.IsDir() {
		name := path.Base(src.Path)
		if src.Path == "" {
			name = src.Volume
		}
		target = filepath.Join(local, name)
	}
	if !dir {
		return downloadVolumeFile(ctx, c, src, target, nil)
	}
	return downloadVolumeDir(ctx, c, src, target)
}

func downloadVolumeDir(ctx context.Context, c *Client, src volumeRef, target string) error {
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	list, err := listVolumeDir(ctx, c, src.Volume, src.Path)
	if err != nil {
		return err
	}
	for _, e := range list {
		if e.Name == "" || e.Name == "." || e.Name == ".." || strings.ContainsAny(e.Name, `/\`) {
			continue // never write outside target, whatever the server answers
		}
		child := volumeRef{src.Volume, path.Join(src.Path, e.Name)}
		if e.Dir {
			err = downloadVolumeDir(ctx, c, child, filepath.Join(target, e.Name))
		} else {
			err = downloadVolumeFile(ctx, c, child, filepath.Join(target, e.Name), nil)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// downloadVolumeFile writes a file of a volume to target, or to w when set.
func downloadVolumeFile(ctx context.Context, c *Client, src volumeRef, target string, w io.Writer) error {
	resp, err := c.Stream(ctx, "GET", volumeFilesPath(c, src.Volume, "/content", src.Path, nil), nil, "")
	if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	defer resp.Body.Close()
	if w != nil {
		_, err = io.Copy(w, resp.Body)
		return err
	}
	tmp := target + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, target)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	fmt.Println(src, "->", target)
	return nil
}

func volumeRmCmd() *cobra.Command {
	var recursive bool
	cmd := &cobra.Command{
		Use:     "rm VOLUME | VOLUME:PATH",
		Aliases: []string{"remove"},
		Short:   "Delete a volume (nothing may use it), or a file or folder in it",
		Long: `With VOLUME alone, delete the volume and all its files; no application or job
of the workspace may mount it. With VOLUME:PATH, delete one file of the
volume, or a folder and everything in it with -r.`,
		Example: `  capi infra volumes rm renders
  capi infra volumes rm assets:chars/old.yaml
  capi infra volumes rm renders:tmp -r`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := connect()
			if err != nil {
				return err
			}
			ref, inside := parseVolumeRef(args[0])
			if !inside {
				if recursive {
					return errors.New("-r deletes a folder in a volume: write VOLUME:PATH")
				}
				if err := c.Do(cmd.Context(), "DELETE", c.ws("/volumes/"+url.PathEscape(args[0])), nil, nil); err != nil {
					return err
				}
				fmt.Println(args[0], "removed")
				return nil
			}
			if ref.Path == "" {
				return fmt.Errorf("to delete the whole volume run: capi infra volumes rm %s", ref.Volume)
			}
			var extra url.Values
			if recursive {
				extra = url.Values{"recursive": {"true"}}
			}
			if err := c.Do(cmd.Context(), "DELETE", volumeFilesPath(c, ref.Volume, "", ref.Path, extra), nil, nil); err != nil {
				return err
			}
			fmt.Println(ref, "removed")
			return nil
		},
	}
	cmd.Flags().BoolVarP(&recursive, "recursive", "r", false, "delete a folder and everything in it")
	return cmd
}
