package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/userdata"
)

// videoSource says which file a video block plays: its volume, the path in
// it, a caption and a stamp that changes when the file to play changes.
func videoSource(ctx context.Context, st *userdata.Store, ws string, b domain.AppBlock) (volume, path, caption, stamp string, err error) {
	p := b.Props
	volume = propStr(p, "volume")
	if volume == "" {
		return "", "", "", "", fmt.Errorf("choose the volume the video is in")
	}
	if f := propStr(p, "file"); f != "" {
		return volume, f, "", "", nil
	}
	table, col := propStr(p, "table"), propStr(p, "column")
	if table == "" || col == "" {
		return "", "", "", "", fmt.Errorf("set the file, or a table and the column with the file")
	}
	if st == nil {
		return "", "", "", "", errors.New("tables are not available on this server")
	}
	rows, _, err := st.Select(ctx, ws, table, userdata.Query{Where: propFilters(p), Sort: []userdata.Sort{{Column: "id", Desc: true}}, Limit: 1})
	if err != nil || len(rows) == 0 {
		return volume, "", "", "", err
	}
	path, _ = rows[0][col].(string)
	if tc := propStr(p, "titleColumn"); tc != "" && rows[0][tc] != nil {
		caption = fmt.Sprint(rows[0][tc])
	}
	return volume, path, caption, fmt.Sprint(rows[0]["id"], rows[0]["updated_at"]), nil
}

// videoData answers a video block's data request.
func (s *Server) videoData(w http.ResponseWriter, r *http.Request, a domain.App, b domain.AppBlock) {
	_, path, caption, stamp, err := videoSource(r.Context(), s.UserData, a.WorkspaceID, b)
	if err != nil {
		s.tableFail(w, r, err)
		return
	}
	if path == "" {
		writeJSON(w, http.StatusOK, map[string]any{"empty": true})
		return
	}
	src := "/api/v1/apps/" + url.PathEscape(a.ID) + "/blocks/" + url.PathEscape(b.ID) + "/file?v=" + url.QueryEscape(path+"|"+stamp)
	writeJSON(w, http.StatusOK, map[string]any{"src": src, "caption": caption, "name": path[strings.LastIndex(path, "/")+1:]})
}

// blockFile streams the file a video block plays, with range requests so
// players can seek. Only the file the block points to can be read, and only
// from a volume of the app's workspace.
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
	volume, path, _, _, err := videoSource(r.Context(), s.UserData, a.WorkspaceID, b)
	if err != nil || path == "" {
		writeError(w, http.StatusNotFound, "not_found", "there is no video to play yet")
		return
	}
	owned, err := s.Store.Volumes(r.Context(), a.WorkspaceID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	files, can := s.Containers.(container.VolumeFiles)
	if !can || !slices.Contains(owned, volume) {
		writeError(w, http.StatusNotFound, "not_found", "volume "+volume+" is not readable here")
		return
	}
	f, err := files.OpenVolumeFile(volume, path)
	// A path as the job saw it ("/out/x.mp4", volume mounted at /out).
	if errors.Is(err, container.ErrNotFound) && strings.HasPrefix(path, "/") && strings.Count(path, "/") > 1 {
		f, err = files.OpenVolumeFile(volume, path[strings.Index(path[1:], "/")+1:])
	}
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "the video file is not in volume "+volume)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "not_found", "the video file is not in volume "+volume)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}
