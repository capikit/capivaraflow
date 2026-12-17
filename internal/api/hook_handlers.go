package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// Limits of module trigger deliveries.
const (
	maxHookBody   = 1 << 20 // services send small JSON bodies
	hookPerMinute = 600     // per workflow
)

var lastHookPrune atomic.Int64

// moduleHook serves /hooks/m/{workflow}[/{node}]: a module trigger's public
// address. In order: size cap and rate limit, the subscription handshake
// (GET), the signature over the raw body, the trigger's events script and
// filters, deduplication, then one queued run per event. It answers at once;
// services retry failed deliveries, and deduplication makes that safe.
// Nothing of the body, the signature or the connection is logged.
func (s *Server) moduleHook(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "wf")
	if n := chi.URLParam(r, "node"); n != "" {
		key += "/" + n
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET or POST")
		return
	}
	hook, ok := s.Scheduler.ModuleHook(key)
	if !ok {
		writeError(w, http.StatusNotFound, "webhook_not_found", "no active workflow listens on this address")
		return
	}
	if !s.hookLimiter.allow(hook.WorkflowID) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many deliveries; try again in a minute")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxHookBody))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the request is too large")
		return
	}
	typ, ok := s.Engine.Registry().Get(hook.Type)
	trig, isHook := typ.(nodes.HookTrigger)
	if !ok || !isHook {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the module of this trigger is not installed")
		return
	}
	ctx := r.Context()
	var cred map[string]any
	if hook.Credential != "" && s.Scheduler.Secrets != nil {
		if cred, err = s.Scheduler.Secrets(ctx, hook.WorkspaceID, hook.Credential); err != nil {
			s.Log.Warn("module trigger: connection not readable", "workflow", hook.WorkflowID, "node", hook.NodeID, "type", hook.Type)
			writeError(w, http.StatusServiceUnavailable, "unavailable", "the trigger's connection cannot be read")
			return
		}
	}
	res, err := trig.Hook(ctx, nodes.Delivery{Method: r.Method, Query: r.URL.Query(), Header: r.Header, Body: body}, hook.Params, cred)
	switch {
	case errors.Is(err, nodes.ErrHookForbidden):
		// The reason (no header, wrong signature) helps whoever sets the
		// service up; it never holds the secret.
		s.Log.Info("module trigger: refused delivery", "workflow", hook.WorkflowID, "type", hook.Type, "reason", err.Error())
		writeError(w, http.StatusForbidden, "forbidden", err.Error())
		return
	case errors.Is(err, nodes.ErrHookBadRequest):
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	case err != nil:
		s.Log.Warn("module trigger: events failed", "workflow", hook.WorkflowID, "type", hook.Type, "error", err.Error())
		writeError(w, http.StatusInternalServerError, "events_failed", "the trigger could not read this delivery")
		return
	}
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, res.Answer)
		return
	}
	s.pruneHookEvents()
	started, dup := 0, 0
	for i, ev := range res.Events {
		if id := res.IDs[i]; id != "" {
			fresh, err := s.Store.ClaimTriggerEvent(ctx, hook.WorkflowID, hook.Type, id)
			if err != nil {
				s.Log.Error("module trigger: dedup", "workflow", hook.WorkflowID, "error", err)
				writeError(w, http.StatusServiceUnavailable, "unavailable", "try again later")
				return
			}
			if !fresh {
				dup++
				continue
			}
		}
		vid := hook.VersionID
		ex := &domain.Execution{ID: domain.NewID(), WorkspaceID: hook.WorkspaceID, WorkflowID: hook.WorkflowID, VersionID: &vid,
			Mode: domain.ModeWebhook, Graph: hook.Graph, StartNode: hook.NodeID, TriggerData: ev}
		if err := s.Engine.Submit(context.WithoutCancel(ctx), ex); err != nil {
			if id := res.IDs[i]; id != "" { // so the service's retry starts it
				_ = s.Store.ForgetTriggerEvent(context.WithoutCancel(ctx), hook.WorkflowID, hook.Type, id)
			}
			s.Log.Error("module trigger: run not queued", "workflow", hook.WorkflowID, "error", err)
			writeError(w, http.StatusServiceUnavailable, "unavailable", "try again later")
			return
		}
		started++
	}
	writeJSON(w, http.StatusOK, map[string]any{"received": res.Received, "started": started, "duplicates": dup,
		"filtered": res.Received - len(res.Events)})
}

// pruneHookEvents forgets old deduplication keys, at most once an hour.
func (s *Server) pruneHookEvents() {
	now := time.Now().Unix()
	last := lastHookPrune.Load()
	if now-last < 3600 || !lastHookPrune.CompareAndSwap(last, now) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := s.Store.PruneTriggerEvents(ctx); err != nil && !strings.Contains(err.Error(), "closed") {
			s.Log.Warn("module trigger: prune", "error", err)
		}
	}()
}
