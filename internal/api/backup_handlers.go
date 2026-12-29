package api

import (
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/backup"
	"capivaraflow/internal/domain"
)

// Backups of the whole server belong to instance administrators: a backup
// holds every workspace (secrets stay sealed by the master key).
func (s *Server) adminOnly(w http.ResponseWriter, r *http.Request) bool {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server manage backups")
		return false
	}
	if s.Backups == nil {
		writeError(w, http.StatusNotFound, "not_found", "backups are not available on this server")
		return false
	}
	return true
}

type backupList struct {
	Backups  []backup.Info `json:"backups"`
	Dir      string        `json:"dir"`
	Schedule string        `json:"schedule"`
	Next     *time.Time    `json:"next,omitempty"`
	Keep     int           `json:"keep"`
	KeepDays int           `json:"keepDays"`
	Volumes  bool          `json:"volumes"`
	Database string        `json:"database"` // included | external
	Disks    []backup.Disk `json:"disks"`    // how full the server's disks are
	backup.Status
}

func (s *Server) listBackups(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r) {
		return
	}
	list, err := s.Backups.List()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	set := s.Backups.Settings()
	out := backupList{Backups: list, Dir: s.Backups.Dir, Schedule: set.Schedule, Keep: set.Keep, KeepDays: set.KeepDays,
		Volumes: s.Backups.Volumes && s.Backups.VolumesDir != "", Database: "external", Disks: s.Backups.Disks(), Status: s.Backups.Status()}
	if s.Backups.Driver == "sqlite" {
		out.Database = "included"
	}
	if next := s.Backups.Next(); !next.IsZero() {
		out.Next = &next
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createBackup(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r) {
		return
	}
	// A large server takes minutes: the backup runs in the background and
	// GET /backups reports it (running, lastError) until it is listed.
	if err := s.Backups.Begin("manual", nil); err != nil {
		writeError(w, http.StatusConflict, "conflict", err.Error())
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "instance.backup.create"})
	writeJSON(w, http.StatusAccepted, s.Backups.Status())
}

// saveBackupSettings changes when backups are made and how long they are
// kept; it takes effect at once and survives a restart.
func (s *Server) saveBackupSettings(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r) {
		return
	}
	var in backup.Settings
	if !decode(w, r, &in) {
		return
	}
	if err := s.Backups.Configure(r.Context(), in); err != nil {
		s.fail(w, r, err)
		return
	}
	set := s.Backups.Settings()
	s.auditEvent(r, domain.AuditEvent{Action: "instance.backup.settings",
		Details: map[string]any{"schedule": set.Schedule, "keep": set.Keep, "keepDays": set.KeepDays}})
	s.listBackups(w, r)
}

func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r) {
		return
	}
	name := chi.URLParam(r, "name")
	p, err := s.Backups.Path(name)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "no backup with that name")
		return
	}
	f, err := os.Open(p)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	s.auditEvent(r, domain.AuditEvent{Action: "instance.backup.download", Target: name, TargetName: name})
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeContent(w, r, name, st.ModTime(), f)
}

func (s *Server) deleteBackup(w http.ResponseWriter, r *http.Request) {
	if !s.adminOnly(w, r) {
		return
	}
	name := chi.URLParam(r, "name")
	if err := s.Backups.Delete(name); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "not_found", "no backup with that name")
			return
		}
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "instance.backup.delete", Target: name, TargetName: name})
	w.WriteHeader(http.StatusNoContent)
}
