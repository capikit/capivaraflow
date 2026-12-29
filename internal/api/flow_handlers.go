package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/nodes/core"
	"capivaraflow/internal/scheduler"
	"capivaraflow/internal/store"
)

// Paused runs (waits and approvals), hosted forms and the resume address of
// webhook waits. The public handlers here check a per-run link token or a
// published form path themselves.

// resumeWebhook serves /webhook-resume/<execution>/<token>: it resumes the
// run's "Wait until its address is called" steps with the request.
func (s *Server) resumeWebhook(w http.ResponseWriter, r *http.Request) {
	execID, token := chi.URLParam(r, "exec"), chi.URLParam(r, "token")
	if !s.Engine.CheckLinkToken(execID, token) {
		writeError(w, http.StatusNotFound, "not_found", "unknown or expired resume address")
		return
	}
	data, err := requestData(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	resumed := 0
	for _, wt := range s.Engine.Waits("", execID) {
		if wt.Kind != "webhook" {
			continue
		}
		if _, err := s.Engine.Resume(wt.ID, data); err == nil {
			resumed++
		} else if errors.Is(err, engine.ErrCopied) {
			s.fail(w, r, err)
			return
		}
	}
	if resumed == 0 {
		writeError(w, http.StatusConflict, "not_waiting", "this run is not waiting for a call now")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"executionId": execID, "resumed": resumed})
}

// --- hosted forms ---

// publicForm finds a form: the published one at path, or with ?test=1 the
// draft one (for building).
func (s *Server) publicForm(r *http.Request, path string, test bool) (scheduler.Form, bool) {
	if !test {
		return s.Scheduler.Form(path)
	}
	ctx := r.Context()
	u, _, _ := s.optionalUser(r)
	wfs, err := s.Store.AllWorkflows(ctx)
	if err != nil {
		return scheduler.Form{}, false
	}
	for _, wf := range wfs {
		for _, n := range wf.Graph.Nodes {
			if n.Type == "trigger.form" && !n.Disabled && scheduler.NormalizePath(fmt.Sprint(n.Params["path"])) == path {
				if role, err := s.Store.MemberRole(ctx, wf.WorkspaceID, u.ID); err != nil || !role.Can(domain.ActEdit) {
					break
				}
				return scheduler.Form{WorkspaceID: wf.WorkspaceID, WorkflowID: wf.ID, NodeID: n.ID, Params: n.Params, Graph: wf.Graph}, true
			}
		}
	}
	return scheduler.Form{}, false
}

func formPath(r *http.Request) (string, bool) {
	return scheduler.NormalizePath(chi.URLParam(r, "*")), r.URL.Query().Get("test") == "1"
}

// formOf finds the form a request asks for, and answers when there is none.
func (s *Server) formOf(w http.ResponseWriter, r *http.Request) (f scheduler.Form, path string, test, ok bool) {
	path, test = formPath(r)
	if _, signed, readOnly := s.optionalUser(r); test && (!signed || readOnly) {
		// The form of a draft is for who builds it: the page asks to sign in.
		writeError(w, http.StatusUnauthorized, "unauthorized", "sign in to test this form")
		return f, path, test, false
	}
	if f, ok = s.publicForm(r, path, test); !ok {
		writeError(w, http.StatusNotFound, "form_not_found", "no active workflow has a form at this address")
	}
	return f, path, test, ok
}

// getForm serves a form's definition to its public page.
func (s *Server) getForm(w http.ResponseWriter, r *http.Request) {
	f, _, test, ok := s.formOf(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"form": core.FormFrom(f.Params), "test": test})
}

// sendForm checks a submission and starts the form's workflow with it.
func (s *Server) sendForm(w http.ResponseWriter, r *http.Request) {
	f, path, _, ok := s.formOf(w, r)
	if !ok {
		return
	}
	if !s.appLimiter.allow("form|" + path + "|" + clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many submissions; try again in a minute")
		return
	}
	values := map[string]any{}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the submission is larger than 1 MiB")
		return
	}
	if strings.Contains(r.Header.Get("Content-Type"), "x-www-form-urlencoded") {
		q, err := url.ParseQuery(string(body))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_body", "invalid form body")
			return
		}
		for k, v := range q {
			values[k] = v[0]
		}
	} else if len(body) > 0 {
		var in struct {
			Values map[string]any `json:"values"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body")
			return
		}
		if in.Values != nil {
			values = in.Values
		}
	}
	form := core.FormFrom(f.Params)
	item, problems := form.Check(values)
	if len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":  map[string]any{"code": "invalid_answers", "message": "some answers need a fix"},
			"fields": problems})
		return
	}
	ex := &domain.Execution{WorkspaceID: f.WorkspaceID, WorkflowID: f.WorkflowID, Mode: domain.ModeForm,
		Graph: f.Graph, StartNode: f.NodeID, TriggerData: item}
	if f.VersionID != "" {
		vid := f.VersionID
		ex.VersionID = &vid
	}
	if err := s.Engine.Submit(context.Background(), ex); err != nil {
		s.fail(w, r, err)
		return
	}
	out := map[string]any{"executionId": ex.ID, "afterSubmit": form.AfterSubmit, "message": form.Message}
	// The page goes there on capivaraflow's origin: only http(s) or a path.
	if form.AfterSubmit == "redirect" && safeRedirect(form.RedirectURL) {
		out["redirectUrl"] = form.RedirectURL
	}
	writeJSON(w, http.StatusOK, out)
}

// --- approvals and waits ---

func approvals(waits []engine.Wait) []engine.Wait {
	out := []engine.Wait{}
	for _, wt := range waits {
		if wt.Kind == "approval" {
			out = append(out, wt)
		}
	}
	return out
}

// getApproval lists the questions a run is waiting on, for its approval
// page (/approval/<execution>/<token>).
func (s *Server) getApproval(w http.ResponseWriter, r *http.Request) {
	execID := chi.URLParam(r, "exec")
	if !s.Engine.CheckLinkToken(execID, chi.URLParam(r, "token")) {
		writeError(w, http.StatusNotFound, "approval_not_found", "unknown or expired approval address")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"executionId": execID, "approvals": approvals(s.Engine.Waits("", execID))})
}

type answerInput struct {
	WaitID   string         `json:"waitId"`
	Decision string         `json:"decision"` // approved | rejected
	Comment  string         `json:"comment"`
	Data     map[string]any `json:"data"` // for webhook waits answered by a member
}

// checkAnswer turns an answer into what the paused step receives.
func checkAnswer(wt engine.Wait, in answerInput, by string) (map[string]any, error) {
	if wt.Kind != "approval" {
		data := in.Data
		if data == nil {
			data = map[string]any{}
		}
		if wt.Kind == "webhook" {
			return map[string]any{"body": data, "query": map[string]any{}, "headers": map[string]any{}, "method": "API", "answeredBy": by}, nil
		}
		return data, nil
	}
	if in.Decision != "approved" && in.Decision != "rejected" {
		return nil, domain.Invalid("decision", "decision must be approved or rejected")
	}
	in.Comment = strings.TrimSpace(in.Comment)
	if len(in.Comment) > 10000 {
		return nil, domain.Invalid("comment", "the answer is too long")
	}
	if wt.Info["comment"] == "required" && in.Comment == "" {
		return nil, domain.Invalid("comment", "a written answer is required")
	}
	if wt.Info["comment"] == "none" {
		in.Comment = ""
	}
	return map[string]any{"decision": in.Decision, "comment": in.Comment, "answeredBy": by}, nil
}

// answerApproval answers a run's question from its approval page.
func (s *Server) answerApproval(w http.ResponseWriter, r *http.Request) {
	execID := chi.URLParam(r, "exec")
	if !s.Engine.CheckLinkToken(execID, chi.URLParam(r, "token")) {
		writeError(w, http.StatusNotFound, "approval_not_found", "unknown or expired approval address")
		return
	}
	var in answerInput
	if !decode(w, r, &in) {
		return
	}
	for _, wt := range approvals(s.Engine.Waits("", execID)) {
		if wt.ID != in.WaitID {
			continue
		}
		data, err := checkAnswer(wt, in, "")
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if _, err := s.Engine.Resume(wt.ID, data); errors.Is(err, domain.ErrNotFound) {
			writeError(w, http.StatusConflict, "answered", "this question was already answered")
			return
		} else if err != nil {
			s.fail(w, r, err)
			return
		}
		s.Log.Info("approval answered", "execution", execID, "node", wt.NodeName, "decision", data["decision"])
		writeJSON(w, http.StatusOK, map[string]any{"decision": data["decision"]})
		return
	}
	writeError(w, http.StatusConflict, "answered", "this question was already answered or timed out")
}

// mayAnswer reports whether the caller may answer a paused run: someone who
// edits the workspace, and not through a read-only key.
func mayAnswer(r *http.Request) bool {
	role, _ := r.Context().Value(ctxRole).(domain.Role)
	key, _ := r.Context().Value(ctxAPIKey).(*store.APIKey)
	return role.Can(domain.ActEdit) && (key == nil || !key.ReadOnly)
}

// answerAddress finds the addresses that answer a paused run (engine.Links),
// written as they are or inside another address.
var answerAddress = regexp.MustCompile(`((?:/|%2[Ff])(?:approval|webhook-resume)(?:/|%2[Ff])[0-9A-Za-z-]+(?:/|%2[Ff]))[0-9a-f]{40}`)

// asReader is what the caller gets of a run's data. A run is answered by
// whoever has its address, and steps pass that address on (an e-mail, a log):
// who may only look reads it without its last part.
func asReader(r *http.Request, data []byte) []byte {
	if mayAnswer(r) {
		return data
	}
	return answerAddress.ReplaceAll(data, []byte("${1}…"))
}

// writeRun sends what comes from runs, as the caller may read it.
func (s *Server) writeRun(w http.ResponseWriter, r *http.Request, v any) {
	data, err := json.Marshal(v)
	if !s.succeeded(w, r, err) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(append(asReader(r, data), '\n'))
}

// listWaits lists the paused steps of the workspace (?execution= narrows).
// Members who may answer also get the run's links, to pass them on.
func (s *Server) listWaits(w http.ResponseWriter, r *http.Request) {
	type listed struct {
		engine.Wait
		Links *nodes.RunLinks `json:"links,omitempty"`
	}
	out := []listed{}
	for _, wt := range s.Engine.Waits(wsID(r), r.URL.Query().Get("execution")) {
		l := listed{Wait: wt}
		if mayAnswer(r) {
			links := s.Engine.Links(wt.ExecutionID)
			l.Links = &links
		}
		out = append(out, l)
	}
	s.writeRun(w, r, out)
}

// answerWait answers a paused step as a member: approves or rejects an
// approval, resumes a webhook wait with data, or ends a timed wait now.
func (s *Server) answerWait(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "wid")
	var wt *engine.Wait
	for _, x := range s.Engine.Waits(wsID(r), "") {
		if x.ID == id {
			wt = &x
			break
		}
	}
	if wt == nil {
		writeError(w, http.StatusNotFound, "not_found", "no step is waiting with this id (answered, timed out or stopped)")
		return
	}
	var in answerInput
	if !decode(w, r, &in) {
		return
	}
	u := userFrom(r)
	by := u.Email
	if u.Name != "" {
		by = u.Name
	}
	data, err := checkAnswer(*wt, in, by)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if _, err := s.Engine.Resume(id, data); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeError(w, http.StatusConflict, "answered", "this step was already answered")
			return
		}
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, domain.AuditEvent{Action: "wait.answer", Target: wt.ExecutionID, TargetName: wt.NodeName, WorkflowID: wt.WorkflowID,
		ExecutionID: wt.ExecutionID, Details: map[string]any{"kind": wt.Kind, "decision": data["decision"]}})
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "kind": wt.Kind, "decision": data["decision"]})
}
