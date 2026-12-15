package api

import (
	"capivaraflow/internal/gitevent"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/scheduler"
)

func fmtAny(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

func requestData(r *http.Request) (map[string]any, error) {
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 10<<20))
	if err != nil {
		return nil, err
	}
	var parsed any
	ct := r.Header.Get("Content-Type")
	switch {
	case len(body) == 0:
		parsed = map[string]any{}
	case strings.Contains(ct, "json"):
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, fmt.Errorf("invalid JSON body")
		}
	case strings.Contains(ct, "x-www-form-urlencoded"):
		_ = r.ParseForm()
		m := map[string]any{}
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		if err := r.ParseForm(); err == nil {
			for k, v := range r.PostForm {
				if len(v) == 1 {
					m[k] = v[0]
				} else {
					m[k] = v
				}
			}
		}
		parsed = m
	default:
		if err := json.Unmarshal(body, &parsed); err != nil {
			parsed = string(body)
		}
	}
	q := map[string]any{}
	for k, v := range r.URL.Query() {
		if len(v) == 1 {
			q[k] = v[0]
		} else {
			q[k] = v
		}
	}
	h := map[string]any{}
	for k := range r.Header {
		lk := strings.ToLower(k)
		if lk == "cookie" || lk == "authorization" || lk == "x-webhook-secret" {
			continue
		}
		h[lk] = r.Header.Get(k)
	}
	return map[string]any{"body": parsed, "query": q, "headers": h, "method": r.Method}, nil
}

// webhook serves /webhook/<path> (published, active workflows) and
// /webhook-test/<path> (current drafts, for building).
func (s *Server) webhook(test bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		prefix := "/webhook/"
		if test {
			prefix = "/webhook-test/"
		}
		path := scheduler.NormalizePath(strings.TrimPrefix(r.URL.Path, prefix))
		var hook scheduler.Webhook
		var found bool
		if test {
			hook, found = s.findTestWebhook(r.Context(), path)
		} else {
			hook, found = s.Scheduler.Webhook(path)
		}
		if !found {
			writeError(w, http.StatusNotFound, "webhook_not_found", "no active workflow listens on this path")
			return
		}
		if hook.Method != "ANY" && !strings.EqualFold(hook.Method, r.Method) {
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "this webhook expects "+hook.Method)
			return
		}
		if hook.Git != nil {
			s.gitWebhook(w, r, hook)
			return
		}
		if hook.Secret != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Webhook-Secret")), []byte(hook.Secret)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid webhook secret")
			return
		}
		data, err := requestData(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
			return
		}
		ex := &domain.Execution{ID: domain.NewID(), WorkspaceID: hook.WorkspaceID, WorkflowID: hook.WorkflowID, Mode: domain.ModeWebhook,
			Graph: hook.Graph, StartNode: hook.NodeID, TriggerData: data}
		if hook.VersionID != "" {
			vid := hook.VersionID
			ex.VersionID = &vid
		}
		s.startAndAnswer(w, r, ex, hook.Respond)
	}
}

// webhookWait bounds how long a webhook request waits for its run's answer.
const webhookWait = 2 * time.Minute

// startAndAnswer queues a run started by an HTTP request and answers the
// request as the trigger asks: at once (202), with the last step's items, or
// with what an "Answer the request" step (core.respond) chose.
func (s *Server) startAndAnswer(w http.ResponseWriter, r *http.Request, ex *domain.Execution, respond string) {
	var answer <-chan nodes.HTTPResponse
	if respond == "respondNode" {
		ch, forget := s.Engine.ExpectResponse(ex.ID)
		defer forget()
		answer = ch
	}
	// A request that waits for the run is refused while the server drains;
	// one answered at once is queued and runs after the restart.
	submit := s.Engine.Submit
	if respond == "lastNode" || respond == "respondNode" {
		submit = s.Engine.SubmitNow
	}
	if err := submit(context.Background(), ex); err != nil {
		s.fail(w, r, err)
		return
	}
	if respond != "lastNode" && respond != "respondNode" {
		writeJSON(w, http.StatusAccepted, map[string]any{"executionId": ex.ID})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), webhookWait)
	defer cancel()
	finished := make(chan domain.Execution, 1)
	go func() {
		res, err := s.Engine.Wait(ctx, ex.WorkspaceID, ex.ID)
		if err == nil {
			finished <- res
		}
	}()
	var res domain.Execution
	select {
	case a := <-answer:
		writeAnswer(w, a)
		return
	case res = <-finished:
		select { // the answer may have come just before the end
		case a := <-answer:
			writeAnswer(w, a)
			return
		default:
		}
	case <-ctx.Done():
		writeJSON(w, http.StatusAccepted, map[string]any{"executionId": ex.ID, "status": "running"})
		return
	}
	if res.Status != domain.StatusSuccess {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"executionId": ex.ID, "status": res.Status, "error": res.Error})
		return
	}
	var last []domain.Item
	if len(res.NodeRuns) > 0 {
		lr := res.NodeRuns[len(res.NodeRuns)-1]
		for _, items := range lr.Output {
			last = append(last, items...)
		}
	}
	switch len(last) {
	case 0:
		writeJSON(w, http.StatusOK, map[string]any{"executionId": ex.ID, "status": "success"})
	case 1:
		writeJSON(w, http.StatusOK, last[0])
	default:
		writeJSON(w, http.StatusOK, last)
	}
}

// writeAnswer sends the response a workflow chose.
func writeAnswer(w http.ResponseWriter, a nodes.HTTPResponse) {
	for k, v := range a.Headers {
		if strings.ContainsAny(k+v, "\r\n") {
			continue
		}
		w.Header().Set(k, v)
	}
	// A workflow's page is served from capivaraflow's own origin; the sandbox
	// gives it an origin of its own, so its scripts cannot act as the
	// signed-in member who opens it.
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-popups allow-modals allow-downloads")
	if a.Status == 0 {
		a.Status = http.StatusOK
	}
	w.WriteHeader(a.Status)
	if len(a.Body) > 0 && a.Status != http.StatusNoContent && a.Status != http.StatusNotModified {
		_, _ = w.Write(a.Body)
	}
}

// gitWebhook starts a run for an event of a git host. The host must prove
// it has the trigger's secret; events the trigger does not listen for are
// answered 200 so the host does not mark the delivery as failed.
func (s *Server) gitWebhook(w http.ResponseWriter, r *http.Request, hook scheduler.Webhook) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 10<<20))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "invalid_body", "the request is too large")
		return
	}
	if err := gitevent.Verify(hook.Git.Provider, hook.Secret, r.Header, body); err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", err.Error())
		return
	}
	ev, err := gitevent.Parse(hook.Git.Provider, r.Header, body)
	if errors.Is(err, gitevent.ErrUnknown) {
		writeJSON(w, http.StatusOK, map[string]any{"ignored": "this trigger starts on a push, a tag or a pull request"})
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if ev.Kind == gitevent.Ping {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if !gitevent.Wanted(ev, hook.Git.Events, hook.Git.Branches) {
		writeJSON(w, http.StatusOK, map[string]any{"ignored": "this trigger does not listen for this event or branch"})
		return
	}
	data := map[string]any{}
	raw, _ := json.Marshal(ev)
	_ = json.Unmarshal(raw, &data)
	var payload any
	_ = json.Unmarshal(body, &payload)
	data["payload"] = payload
	ex := &domain.Execution{ID: domain.NewID(), WorkspaceID: hook.WorkspaceID, WorkflowID: hook.WorkflowID, Mode: domain.ModeWebhook,
		Graph: hook.Graph, StartNode: hook.NodeID, TriggerData: data}
	if hook.VersionID != "" {
		vid := hook.VersionID
		ex.VersionID = &vid
	}
	s.startAndAnswer(w, r, ex, "immediately")
}

func (s *Server) findTestWebhook(ctx context.Context, path string) (scheduler.Webhook, bool) {
	wfs, err := s.Store.AllWorkflows(ctx)
	if err != nil {
		return scheduler.Webhook{}, false
	}
	for _, wf := range wfs {
		for _, n := range wf.Graph.Nodes {
			if (n.Type != "trigger.webhook" && n.Type != "trigger.git") || n.Disabled {
				continue
			}
			if scheduler.NormalizePath(fmt.Sprint(n.Params["path"])) != path {
				continue
			}
			str := func(k, def string) string {
				if v, ok := n.Params[k].(string); ok && v != "" {
					return v
				}
				return def
			}
			if n.Type == "trigger.git" {
				return scheduler.Webhook{WorkspaceID: wf.WorkspaceID, WorkflowID: wf.ID, NodeID: n.ID, Method: "POST",
					Respond: "immediately", Secret: str("secret", ""), Graph: wf.Graph, Git: scheduler.GitHookOf(n.Params)}, true
			}
			return scheduler.Webhook{WorkspaceID: wf.WorkspaceID, WorkflowID: wf.ID, NodeID: n.ID, Method: str("method", "POST"),
				Respond: str("respond", "immediately"), Secret: str("secret", ""), Graph: wf.Graph}, true
		}
	}
	return scheduler.Webhook{}, false
}
