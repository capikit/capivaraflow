package scheduler

import (
	"strings"
	"time"

	"capivaraflow/internal/store"
)

// checksAlert is how long a trigger's checks fail before it is worth telling
// people: some ask every few seconds, and a service may blink.
const checksAlert = 2 * time.Minute

// maxCheckError bounds the message shown in lists.
const maxCheckError = 300

// checked notes how a check for news (a feed, a mailbox, a module's
// trigger) ended. A check that fails starts no run, so this is the only
// place that knows. It is kept in memory: after a restart the next checks
// tell again. hide are values that must not appear in the message.
func (s *Scheduler) checked(workflowID, nodeID string, err error, hide map[string]any) {
	key := workflowID + "/" + nodeID
	if err == nil {
		s.checks.Delete(key)
		return
	}
	now := time.Now().UTC()
	f := store.Failing{Check: true, Since: now}
	if v, ok := s.checks.Load(key); ok {
		f = v.(store.Failing)
	}
	f.Runs++
	f.LastAt = now
	msg := []rune(without(err.Error(), hide))
	if len(msg) > maxCheckError {
		msg = append(msg[:maxCheckError], '…')
	}
	f.Error = string(msg)
	s.checks.Store(key, f)
}

// without replaces a connection's values in a message: a service's address
// may carry its token.
func without(msg string, values map[string]any) string {
	for _, v := range values {
		if text, ok := v.(string); ok && len(text) > 3 {
			msg = strings.ReplaceAll(msg, text, "••••")
		}
	}
	return msg
}

// ChecksFailing is the trigger of an active workflow whose checks for news
// keep failing, or nil.
func (s *Scheduler) ChecksFailing(workflowID string) *store.Failing {
	s.mu.RLock()
	list := s.asking[workflowID]
	s.mu.RUnlock()
	for _, nodeID := range list {
		if v, ok := s.checks.Load(workflowID + "/" + nodeID); ok {
			if f := v.(store.Failing); f.Runs >= store.FailingAlert && f.LastAt.Sub(f.Since) >= checksAlert {
				return &f
			}
		}
	}
	return nil
}
