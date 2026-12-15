package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/media"
)

// The media library: pictures a workspace uploads to use in its apps
// (internal/media). Members list them and editors add and delete them; a
// picture's own address answers anyone who has it, as public apps need.

func (s *Server) listMedia(w http.ResponseWriter, r *http.Request) {
	items, err := s.Media.List(r.Context(), wsID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) uploadMedia(w http.ResponseWriter, r *http.Request) {
	// The form's own framing adds a little to the picture.
	r.Body = http.MaxBytesReader(w, r.Body, media.MaxFileBytes+1<<20)
	f, hdr, err := r.FormFile("file")
	if err != nil {
		s.fail(w, r, domain.Invalid("file", "send one picture in the form field \"file\", up to 10 MB"))
		return
	}
	defer f.Close()
	it, err := s.Media.Add(r.Context(), wsID(r), userFrom(r).ID, hdr.Filename, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "media.upload", Target: it.ID, TargetName: it.Name,
		Details: map[string]any{"type": it.Type, "size": it.Size}})
	writeJSON(w, http.StatusCreated, it)
}

func (s *Server) deleteMedia(w http.ResponseWriter, r *http.Request) {
	it, err := s.Media.Remove(r.Context(), wsID(r), chi.URLParam(r, "id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "media.delete", Target: it.ID, TargetName: it.Name})
	w.WriteHeader(http.StatusNoContent)
}

// serveMedia answers a picture's bytes. The type is the one capivaraflow found in
// the file when it was uploaded, never one the browser guesses.
func (s *Server) serveMedia(w http.ResponseWriter, r *http.Request) {
	it, f, err := s.Media.Open(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "this picture does not exist")
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", it.Type)
	// The address never shows another picture: it can be kept for good.
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("Content-Disposition", "inline")
	http.ServeContent(w, r, "", it.CreatedAt, f)
}
