package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/modules"
)

// listModules lists installed node modules. Everyone signed in sees them:
// their steps are in everyone's palette.
func (s *Server) listModules(w http.ResponseWriter, r *http.Request) {
	if s.Modules == nil {
		writeJSON(w, http.StatusOK, []modules.Info{})
		return
	}
	writeJSON(w, http.StatusOK, s.Modules.List())
}

// moduleTexts answers the translations modules bring for one language.
func (s *Server) moduleTexts(w http.ResponseWriter, r *http.Request) {
	texts := map[string]string{}
	if s.Modules != nil {
		texts = s.Modules.Texts(r.URL.Query().Get("locale"))
	}
	writeJSON(w, http.StatusOK, texts)
}

// moduleIcon serves a module's logo. It comes from whoever wrote the module:
// checked when installed, and here told to run and load nothing even when
// someone opens its address.
func (s *Server) moduleIcon(w http.ResponseWriter, r *http.Request) {
	var b []byte
	if s.Modules != nil {
		b = s.Modules.Logo(chi.URLParam(r, "module"), r.URL.Query().Get("theme") == "dark")
	}
	if b == nil {
		writeError(w, http.StatusNotFound, "not_found", "this module has no logo of its own")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; sandbox")
	h.Set("Cache-Control", "private, max-age=604800")
	_, _ = w.Write(b)
}

// communitySetting is the instance setting that allows installing modules
// written by others. Off until an administrator turns it on.
const communitySetting = "modules.community"

type moduleOptions struct {
	Community bool `json:"community"`
	// Problem is what went wrong the last time the server looked for
	// official modules, or "".
	Problem string `json:"problem,omitempty"`
}

func (s *Server) communityModules(r *http.Request) bool {
	v, err := s.Store.Setting(r.Context(), communitySetting)
	return err == nil && v == "true"
}

func (s *Server) moduleOptions(w http.ResponseWriter, r *http.Request) {
	out := moduleOptions{Community: s.communityModules(r)}
	if s.Modules != nil {
		out.Problem = s.Modules.Problem()
	}
	writeJSON(w, http.StatusOK, out)
}

// saveModuleOptions allows or stops installing community modules. The ones
// already installed keep working: turning it off breaks no workflow.
func (s *Server) saveModuleOptions(w http.ResponseWriter, r *http.Request) {
	if !moduleAdmin(w, r) {
		return
	}
	var in moduleOptions
	if !decode(w, r, &in) {
		return
	}
	if err := s.Store.SetSetting(r.Context(), communitySetting, strconv.FormatBool(in.Community)); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "module.community", Details: map[string]any{"allowed": in.Community}})
	writeJSON(w, http.StatusOK, in)
}

func moduleAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !userFrom(r).IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only administrators of the server manage modules")
		return false
	}
	return true
}

// communityRequest reads the source of a community module, when this
// server allows them.
func (s *Server) communityRequest(w http.ResponseWriter, r *http.Request, in any) bool {
	if !moduleAdmin(w, r) || !decode(w, r, in) || s.Modules == nil {
		return false
	}
	if !s.communityModules(r) {
		writeError(w, http.StatusForbidden, "community_off", "community modules are turned off on this server; an administrator turns them on in Settings > Server")
		return false
	}
	return true
}

// previewModule shows a community module before it is installed.
func (s *Server) previewModule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string `json:"source"`
	}
	if !s.communityRequest(w, r, &in) {
		return
	}
	info, err := s.Modules.Preview(r.Context(), in.Source)
	if err != nil {
		s.fail(w, r, domain.Invalid("source", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// installModule installs, for the whole instance, the community module the
// person was shown and accepted.
func (s *Server) installModule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string `json:"source"`
		Digest string `json:"digest"`
	}
	if !s.communityRequest(w, r, &in) {
		return
	}
	if in.Digest == "" {
		s.fail(w, r, domain.Invalid("digest", "look at the module first (POST /modules/preview) and send the digest it answers"))
		return
	}
	info, err := s.Modules.Install(r.Context(), in.Source, in.Digest)
	if err != nil {
		s.fail(w, r, domain.Invalid("source", err.Error()))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "module.install", Target: info.Module, TargetName: info.Name,
		Details: map[string]any{"version": info.Version, "source": in.Source, "hosts": info.Hosts, "digest": in.Digest}})
	s.modulesChanged() // its triggers may be new, or gone
	writeJSON(w, http.StatusOK, info)
}

// modulesChanged starts and stops the triggers that came and went, and tells
// every open screen that the steps it can offer changed.
func (s *Server) modulesChanged() {
	s.reloadTriggers()
	s.Bus.Publish(eventbus.ServerTopic, "modules.changed", nil)
}

// refreshModules reads the modules folder again and looks up the list of
// official modules, now and not when the server next would.
func (s *Server) refreshModules(w http.ResponseWriter, r *http.Request) {
	if !moduleAdmin(w, r) || s.Modules == nil {
		return
	}
	changed := s.Modules.Scan(true)
	came, err := s.Modules.Sync(r.Context())
	if changed || came {
		s.modulesChanged()
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "modules_unreachable", err.Error())
		return
	}
	s.listModules(w, r)
}

// rollbackModule goes back to the version from before the last update.
func (s *Server) rollbackModule(w http.ResponseWriter, r *http.Request) {
	if !moduleAdmin(w, r) || s.Modules == nil {
		return
	}
	info, err := s.Modules.Rollback(chi.URLParam(r, "module"))
	if err != nil {
		s.fail(w, r, domain.Invalid("module", err.Error()))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "module.rollback", Target: info.Module, TargetName: info.Name,
		Details: map[string]any{"version": info.Version, "from": info.Previous}})
	s.modulesChanged()
	writeJSON(w, http.StatusOK, info)
}

// installOfficial downloads an official module, or its newest version, for
// the whole instance.
func (s *Server) installOfficial(w http.ResponseWriter, r *http.Request) {
	if !moduleAdmin(w, r) || s.Modules == nil {
		return
	}
	info, err := s.Modules.InstallOfficial(r.Context(), chi.URLParam(r, "module"))
	if err != nil {
		s.fail(w, r, domain.Invalid("module", err.Error()))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "module.install", Target: info.Module, TargetName: info.Name,
		Details: map[string]any{"version": info.Version, "official": true}})
	s.modulesChanged()
	writeJSON(w, http.StatusOK, info)
}

// removeModule uninstalls a module; an official one goes back to the list.
func (s *Server) removeModule(w http.ResponseWriter, r *http.Request) {
	if !moduleAdmin(w, r) || s.Modules == nil {
		return
	}
	id := chi.URLParam(r, "module")
	if err := s.Modules.Remove(id); err != nil {
		// Refused too while active workflows start with its triggers.
		s.fail(w, r, domain.Invalid("module", err.Error()))
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "module.remove", Target: id, TargetName: id})
	s.modulesChanged()
	w.WriteHeader(http.StatusNoContent)
}
