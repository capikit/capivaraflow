package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/userdata"
)

// videoListMax bounds the rows a video block offers to pick from.
const videoListMax = 50

// videoClip is one file a video block can play: the path in the volume, a
// caption, a stamp that changes when the file changes and, in table mode,
// the row it came from.
type videoClip struct {
	Row     string
	Path    string
	Caption string
	Stamp   string
}

func (v videoClip) name() string { return v.Path[strings.LastIndex(v.Path, "/")+1:] }

// videoClips says which files a video block plays: its volume and the clips.
// With a file it is that file. With a table it is the newest row matching the
// block's where filters, or, when row is given, that row, but only if it also
// matches them: a visitor can pick among the block's rows, never another
// row or path. n > 1 returns up to n newest rows (the block's list).
func videoClips(ctx context.Context, st *userdata.Store, ws string, b domain.AppBlock, row string, n int) (string, []videoClip, error) {
	p := b.Props
	volume := propStr(p, "volume")
	if volume == "" {
		return "", nil, fmt.Errorf("choose the volume the video is in")
	}
	if f := propStr(p, "file"); f != "" {
		if row != "" {
			return volume, nil, nil
		}
		return volume, []videoClip{{Path: f}}, nil
	}
	table, col := propStr(p, "table"), propStr(p, "column")
	if table == "" || col == "" {
		return "", nil, fmt.Errorf("set the file, or a table and the column with the file")
	}
	if st == nil {
		return "", nil, errors.New("tables are not available on this server")
	}
	where := propFilters(p)
	if row != "" {
		id, err := strconv.ParseInt(row, 10, 64)
		if err != nil || id < 1 {
			return volume, nil, nil
		}
		where = append(where, userdata.Filter{Column: "id", Op: "eq", Value: id})
		n = 1
	}
	if n < 1 {
		n = 1
	}
	rows, _, err := st.Select(ctx, ws, table, userdata.Query{Where: where, Sort: []userdata.Sort{{Column: "id", Desc: true}}, Limit: n})
	if err != nil {
		return volume, nil, err
	}
	tc := propStr(p, "titleColumn")
	var out []videoClip
	for _, r := range rows {
		path, _ := r[col].(string)
		if path == "" {
			continue
		}
		c := videoClip{Row: fmt.Sprint(r["id"]), Path: path, Stamp: fmt.Sprint(r["id"], r["updated_at"])}
		if tc != "" && r[tc] != nil {
			c.Caption = fmt.Sprint(r[tc])
		}
		out = append(out, c)
	}
	return volume, out, nil
}

// videoSrc is the address the player reads a clip from. v is another one for
// another file, so the browser never plays an old one it kept.
func videoSrc(a domain.App, b domain.AppBlock, c videoClip) string {
	mark := sha256.Sum256([]byte(c.Path + "|" + c.Stamp))
	q := url.Values{"v": {hex.EncodeToString(mark[:6])}}
	if c.Row != "" {
		q.Set("row", c.Row)
	}
	return "/api/v1/apps/" + url.PathEscape(a.ID) + "/blocks/" + url.PathEscape(b.ID) + "/file?" + q.Encode()
}

// videoData answers a video block's data request: the clip to play and,
// when the block has a list, the newest rows to pick from.
func (s *Server) videoData(w http.ResponseWriter, r *http.Request, a domain.App, who opener, b domain.AppBlock) {
	list := 0
	if propStr(b.Props, "file") == "" {
		list = propInt(b.Props, "list", 0, videoListMax)
	}
	_, clips, err := videoClips(r.Context(), s.UserData, a.WorkspaceID, b, "", list)
	if err != nil {
		s.blockFailed(w, r, a, who, err)
		return
	}
	if len(clips) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"empty": true})
		return
	}
	c := clips[0]
	out := map[string]any{"src": videoSrc(a, b, c), "caption": c.Caption, "name": c.name(), "download": propBool(b.Props, "download")}
	if list > 0 {
		choices := make([]map[string]any, 0, len(clips))
		for _, c := range clips {
			choices = append(choices, map[string]any{"id": c.Row, "title": c.Caption, "name": c.name(), "src": videoSrc(a, b, c)})
		}
		out["choices"] = choices
	}
	writeJSON(w, http.StatusOK, out)
}

// safeFileName keeps a download's name to plain characters.
func safeFileName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "._")
	if len(out) > 120 {
		out = out[len(out)-120:]
	}
	if out == "" {
		out = "video"
	}
	return out
}

// blockFile streams the file a video block plays, with range requests so
// players can seek. Only a file the block points to can be read (its file,
// or a row that matches its own filters), and only from a volume of the
// app's workspace. With ?download=1, on a block that offers downloads, the
// file comes as an attachment.
func (s *Server) blockFile(w http.ResponseWriter, r *http.Request) {
	a, _, ok := s.openApp(w, r)
	if !ok {
		return
	}
	b, _, ok := a.Block(chi.URLParam(r, "block"))
	if !ok || b.Type != "video" {
		writeError(w, http.StatusNotFound, "not_found", "this block does not exist")
		return
	}
	volume, clips, err := videoClips(r.Context(), s.UserData, a.WorkspaceID, b, r.URL.Query().Get("row"), 1)
	if err != nil || len(clips) == 0 {
		writeError(w, http.StatusNotFound, "not_found", "there is no video to play yet")
		return
	}
	path := clips[0].Path
	res, err := s.Store.InfraResource(r.Context(), a.WorkspaceID, "volume", volume)
	files, can := s.Containers.(container.VolumeFiles)
	if !can || err != nil {
		writeError(w, http.StatusNotFound, "not_found", "this video cannot be played here")
		return
	}
	f, err := files.OpenVolumeFile(res.Ref, path)
	// A path as the job saw it ("/out/x.mp4", volume mounted at /out).
	if errors.Is(err, container.ErrNotFound) && strings.HasPrefix(path, "/") && strings.Count(path, "/") > 1 {
		f, err = files.OpenVolumeFile(res.Ref, path[strings.Index(path[1:], "/")+1:])
	}
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "the file of this video is gone")
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "not_found", "the file of this video is gone")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	ctype, inline := playable(fi.Name())
	w.Header().Set("Content-Type", ctype)
	if !inline || (r.URL.Query().Get("download") == "1" && propBool(b.Props, "download")) {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": safeFileName(fi.Name())}))
	}
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}

// playableTypes are the files a video block shows in the page: audio, video
// and raster pictures. The type comes from this list, never from the
// system's table or the file's bytes.
var playableTypes = map[string]string{
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".ogv": "video/ogg",
	".mov": "video/quicktime", ".mkv": "video/x-matroska",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".ogg": "audio/ogg",
	".oga": "audio/ogg", ".opus": "audio/ogg", ".wav": "audio/wav", ".flac": "audio/flac",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".avif": "image/avif",
}

// playable gives the type to serve a file with and whether it may be shown
// inline. Anything else (HTML, SVG, scripts, documents) goes as an
// attachment of type application/octet-stream, so a file a job wrote in a
// volume never renders on capivaraflow's own origin.
func playable(name string) (ctype string, inline bool) {
	if t, ok := playableTypes[strings.ToLower(filepath.Ext(name))]; ok {
		return t, true
	}
	return "application/octet-stream", false
}
