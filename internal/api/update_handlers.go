package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/update"
)

// updateStatus tells instance administrators whether a newer release exists.
// ?refresh=1 looks it up again now.
func (s *Server) updateStatus(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server manage updates")
		return
	}
	if s.Updates == nil {
		writeJSON(w, http.StatusOK, map[string]any{"current": s.Version, "disabled": true})
		return
	}
	writeJSON(w, http.StatusOK, s.Updates.Status(r.Context(), r.URL.Query().Get("refresh") == "1"))
}

// requestUpdate asks the system updater to install a release the
// administrator approved. capivaraflow restarts when it is installed.
func (s *Server) requestUpdate(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server manage updates")
		return
	}
	var in struct {
		Version string `json:"version"`
	}
	if !decode(w, r, &in) {
		return
	}
	if s.Updates == nil {
		s.fail(w, r, domain.Invalid("version", "update checks are turned off on this server"))
		return
	}
	// A copy of everything first: a release may change the database, and the
	// backup is the way back to the data as it was.
	backupName, err := s.Updates.RequestWithBackup(r.Context(), in.Version, s.backupBeforeUpdate())
	if err != nil {
		s.fail(w, r, domain.Invalid("version", err.Error()))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "instance.update", Target: in.Version, TargetName: in.Version,
		Details: map[string]any{"from": s.Version, "backup": backupName}})
	writeJSON(w, http.StatusAccepted, map[string]any{"requested": in.Version, "backup": backupName})
}

// restartNow cuts short the wait of a server that is restarting: it stops
// now instead of waiting for what still runs (up to exec.drain_timeout).
func (s *Server) restartNow(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server restart the server")
		return
	}
	running, answering := s.Engine.Busy(), 0
	if s.Agent != nil {
		answering = s.Agent.Answering()
	}
	if !s.Engine.StopWaiting() {
		s.fail(w, r, fmt.Errorf("%w: the server is not restarting", domain.ErrConflict))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "instance.restart.now", Target: s.Version, TargetName: s.Version,
		Details: map[string]any{"executionsCut": running, "answersCut": answering}})
	writeJSON(w, http.StatusAccepted, map[string]any{"executionsCut": running, "answersCut": answering})
}

// backupBeforeUpdate makes the copy taken before an update (nil: backups are
// not available here).
func (s *Server) backupBeforeUpdate() func(context.Context) (string, error) {
	if s.Backups == nil {
		return nil
	}
	return func(ctx context.Context) (string, error) {
		info, err := s.Backups.Create(ctx, "update")
		return info.Name, err
	}
}

// autoUpdateStatus says whether the server installs new releases on its own,
// at what time, when it looks next and how its last attempt ended.
func (s *Server) autoUpdateStatus(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server manage updates")
		return
	}
	if s.AutoUpdate == nil {
		writeJSON(w, http.StatusOK, update.AutoStatus{AutoSettings: update.AutoSettings{Mode: update.ModeNotify, At: update.DefaultAutoAt}.Normalize().Filled(),
			Source: "config", Unavailable: "checks-off"})
		return
	}
	writeJSON(w, http.StatusOK, s.AutoUpdate.Status(r.Context()))
}

// saveAutoUpdate chooses between only notifying and installing new releases
// automatically on a schedule {mode: notify|auto, schedule: cron line} or,
// as before, every day at a time of day {mode, at: HH:MM}.
func (s *Server) saveAutoUpdate(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server manage updates")
		return
	}
	var in update.AutoSettings
	if !decode(w, r, &in) {
		return
	}
	if len(in.Schedule) > 200 {
		s.fail(w, r, domain.Invalid("schedule", "the schedule is too long"))
		return
	}
	in = in.Normalize()
	if _, _, err := update.ParseHHMM(in.At); err != nil {
		s.fail(w, r, domain.Invalid("at", err.Error()))
		return
	}
	if in.Schedule != "" {
		if _, err := update.ParseSchedule(in.Schedule); err != nil {
			s.fail(w, r, domain.Invalid("schedule", err.Error()))
			return
		}
	}
	if err := in.Validate(); err != nil {
		s.fail(w, r, domain.Invalid("mode", err.Error()))
		return
	}
	if s.AutoUpdate == nil {
		s.fail(w, r, domain.Invalid("mode", "update checks are turned off on this server (update.check)"))
		return
	}
	if in.Mode == update.ModeAuto && !s.AutoUpdate.Status(r.Context()).Available {
		s.fail(w, r, domain.Invalid("mode", "this server was not installed as a service, so it cannot update itself"))
		return
	}
	before, _ := s.AutoUpdate.Settings(r.Context())
	set, err := s.AutoUpdate.Configure(r.Context(), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "instance.update.settings", Target: set.Mode, TargetName: set.Mode,
		Details: map[string]any{"mode": set.Mode, "schedule": set.Cron(), "previousMode": before.Mode, "previousSchedule": before.Cron()}})
	writeJSON(w, http.StatusOK, s.AutoUpdate.Status(r.Context()))
}

// updateReleases lists the releases this server can install, newest first,
// with the one it runs. ?refresh=1 looks them up again now.
func (s *Server) updateReleases(w http.ResponseWriter, r *http.Request) {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server manage updates")
		return
	}
	if s.Updates == nil {
		writeJSON(w, http.StatusOK, map[string]any{"current": s.Version, "disabled": true, "releases": []any{}})
		return
	}
	list, err := s.Updates.Releases(r.Context(), r.URL.Query().Get("refresh") == "1")
	if err != nil {
		writeError(w, http.StatusBadGateway, "releases", "the releases could not be listed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"current": s.Version, "releases": list})
}

// scheduleNext previews a cron line (?cron=, 5 fields or a descriptor such as
// @daily) as the next times it comes, in the server's local time (?n=, 1 to
// 10, default 3), so a person sees what a schedule means before saving it.
// A line that does not parse answers 400 with why.
func (s *Server) scheduleNext(w http.ResponseWriter, r *http.Request) {
	line := strings.TrimSpace(r.URL.Query().Get("cron"))
	if line == "" || len(line) > 200 {
		s.fail(w, r, domain.Invalid("cron", "a cron line is needed: minute hour day month weekday (for example \"0 4 * * 1\")"))
		return
	}
	n := 3
	if v, err := strconv.Atoi(r.URL.Query().Get("n")); err == nil && v >= 1 && v <= 10 {
		n = v
	}
	sched, err := domain.ParseSchedule(line)
	if err != nil {
		s.fail(w, r, domain.Invalid("cron", fmt.Sprintf("%q is not a valid cron line: %v", line, err)))
		return
	}
	next := []time.Time{}
	t := time.Now()
	if zone := r.URL.Query().Get("timezone"); zone != "" { // the clock the line is read in
		loc, err := time.LoadLocation(zone)
		if err != nil {
			s.fail(w, r, domain.Invalid("timezone", fmt.Sprintf("%q is not a time zone: write it as America/Sao_Paulo", zone)))
			return
		}
		t = t.In(loc)
	}
	for len(next) < n {
		if t = sched.Next(t); t.IsZero() {
			break
		}
		next = append(next, t)
	}
	writeJSON(w, http.StatusOK, map[string]any{"cron": line, "next": next})
}
