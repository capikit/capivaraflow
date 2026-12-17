package api

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra"
	"capivaraflow/internal/store"
)

// volumeView is a named volume of this workspace and what uses it.
type volumeView struct {
	container.VolumeInfo
	UsedBy    []string `json:"usedBy"`    // "service:web", "job:render"
	ProjectID string   `json:"projectId"` // "" for no project
}

// workspaceVolumes maps the named volumes this workspace's applications and
// jobs mount to who mounts them. Host paths are not volumes.
func (s *Server) workspaceVolumes(r *http.Request, ws string) (map[string][]string, error) {
	used := map[string][]string{}
	add := func(kind, name string, vols []domain.ServiceVolume) {
		for _, v := range vols {
			if !filepath.IsAbs(v.Source) {
				used[v.Source] = append(used[v.Source], kind+":"+name)
			}
		}
	}
	svcs, err := s.Store.Services(r.Context(), ws, "")
	if err != nil {
		return nil, err
	}
	for _, sv := range svcs {
		add("service", sv.Name, sv.Volumes)
	}
	jobs, err := s.Store.Jobs(r.Context(), ws)
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		add("job", j.Name, j.Volumes)
	}
	return used, nil
}

func (s *Server) listVolumes(w http.ResponseWriter, r *http.Request) {
	project, all, err := s.projectFilter(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	entries, err := s.Store.VolumeEntries(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	entries = inProject(entries, project, all, func(x store.VolumeEntry) string { return x.ProjectID })
	used, err := s.workspaceVolumes(r, wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	sizes := map[string]container.VolumeInfo{}
	if vs, ok := s.Containers.(container.VolumeStore); ok {
		if list, err := vs.Volumes(r.Context()); err == nil {
			for _, v := range list {
				sizes[v.Name] = v
			}
		}
	}
	out := make([]volumeView, 0, len(entries))
	for _, e := range entries {
		info, ok := sizes[e.Name]
		if !ok {
			info = container.VolumeInfo{Name: e.Name} // made on first use
		}
		out = append(out, volumeView{info, nonNil(used[e.Name]), e.ProjectID})
	}
	writeJSON(w, http.StatusOK, out)
}

// deleteVolume removes a volume's files once nothing of this workspace uses it.
func (s *Server) deleteVolume(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "vol")
	used, err := s.workspaceVolumes(r, wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	owned, err := s.Store.Volumes(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !slices.Contains(owned, name) {
		s.fail(w, r, domain.ErrNotFound)
		return
	}
	if by := used[name]; len(by) > 0 {
		writeError(w, http.StatusConflict, "in_use", "still mounted by "+strings.Join(by, ", ")+"; remove it from them first")
		return
	}
	if vs, ok := s.Containers.(container.VolumeStore); ok {
		err := vs.RemoveVolume(r.Context(), name)
		if errors.Is(err, container.ErrVolumeInUse) {
			writeError(w, http.StatusConflict, "in_use", err.Error())
			return
		}
		if err != nil && !errors.Is(err, container.ErrNotFound) {
			s.fail(w, r, err)
			return
		}
	}
	if err := s.Store.ForgetVolume(r.Context(), wsID(r), name); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "infra.volume.delete", Target: name, TargetName: name})
	w.WriteHeader(http.StatusNoContent)
}

// --- files in volumes -------------------------------------------------------

// volumeFiles reports the infrastructure manager, or answers that there is
// none on this server.
func (s *Server) volumeFiles(w http.ResponseWriter) (*infra.Manager, bool) {
	if s.Infra == nil {
		writeError(w, http.StatusConflict, "unavailable", "infrastructure is unavailable on this server")
		return nil, false
	}
	return s.Infra, true
}

// failVolumeFiles answers an error of a volume file operation.
func (s *Server) failVolumeFiles(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, infra.ErrVolumeFilesUnsupported):
		writeError(w, http.StatusNotImplemented, "unsupported", err.Error())
	case errors.Is(err, infra.ErrVolumeFileTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("%s (%d MB)", err.Error(), s.Infra.VolumeUploadLimit()>>20))
	default:
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", infra.ErrVolumeFileTooLarge.Error())
			return
		}
		s.fail(w, r, err)
	}
}

// listVolumeFiles lists a folder of a volume (?path=, empty for the root).
func (s *Server) listVolumeFiles(w http.ResponseWriter, r *http.Request) {
	m, ok := s.volumeFiles(w)
	if !ok {
		return
	}
	list, err := m.ListVolumeFiles(r.Context(), wsID(r), chi.URLParam(r, "vol"), r.URL.Query().Get("path"))
	if err != nil {
		s.failVolumeFiles(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// downloadVolumeFile streams a file of a volume as an attachment. It is
// never shown inline: what a container wrote could be a page with scripts.
func (s *Server) downloadVolumeFile(w http.ResponseWriter, r *http.Request) {
	m, ok := s.volumeFiles(w)
	if !ok {
		return
	}
	f, fi, err := m.OpenVolumeFile(r.Context(), wsID(r), chi.URLParam(r, "vol"), r.URL.Query().Get("path"))
	if err != nil {
		s.failVolumeFiles(w, r, err)
		return
	}
	defer f.Close()
	disp := mime.FormatMediaType("attachment", map[string]string{"filename": fi.Name()})
	if disp == "" {
		disp = mime.FormatMediaType("attachment", map[string]string{"filename": safeFileName(fi.Name())})
	}
	w.Header().Set("Content-Disposition", disp)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// uploadVolumeFile writes the request body to a path of a volume, making the
// volume and the folders on the way.
func (s *Server) uploadVolumeFile(w http.ResponseWriter, r *http.Request) {
	m, ok := s.volumeFiles(w)
	if !ok {
		return
	}
	vol, p := chi.URLParam(r, "vol"), r.URL.Query().Get("path")
	limit := m.VolumeUploadLimit()
	if r.ContentLength > limit {
		s.failVolumeFiles(w, r, infra.ErrVolumeFileTooLarge)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit+1)
	n, err := m.WriteVolumeFile(r.Context(), wsID(r), vol, p, r.Body)
	if err != nil {
		s.failVolumeFiles(w, r, err)
		return
	}
	rel, _ := infra.CleanVolumePath(p, false)
	s.auditEvent(r, domain.AuditEvent{Action: "infra.volume.file.write", Target: vol, TargetName: vol + ":" + rel,
		Details: map[string]any{"path": rel, "size": n}})
	writeJSON(w, http.StatusOK, map[string]any{"volume": vol, "path": rel, "size": n})
}

// deleteVolumePath deletes a file of a volume, or a folder with
// ?recursive=true.
func (s *Server) deleteVolumePath(w http.ResponseWriter, r *http.Request) {
	m, ok := s.volumeFiles(w)
	if !ok {
		return
	}
	vol, p := chi.URLParam(r, "vol"), r.URL.Query().Get("path")
	recursive := r.URL.Query().Get("recursive") == "true"
	if err := m.RemoveVolumePath(r.Context(), wsID(r), vol, p, recursive); err != nil {
		s.failVolumeFiles(w, r, err)
		return
	}
	rel, _ := infra.CleanVolumePath(p, false)
	s.auditEvent(r, domain.AuditEvent{Action: "infra.volume.file.delete", Target: vol, TargetName: vol + ":" + rel,
		Details: map[string]any{"path": rel, "recursive": recursive}})
	w.WriteHeader(http.StatusNoContent)
}
