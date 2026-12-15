package api

import (
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

// volumeView is a named volume of this workspace and what uses it.
type volumeView struct {
	container.VolumeInfo
	UsedBy []string `json:"usedBy"` // "service:web", "job:render"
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
	names, err := s.Store.Volumes(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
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
	out := make([]volumeView, 0, len(names))
	for _, name := range names {
		info, ok := sizes[name]
		if !ok {
			info = container.VolumeInfo{Name: name} // made on first use
		}
		out = append(out, volumeView{info, nonNil(used[name])})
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
