package engine

import (
	"context"
	"sync"
)

// slots bounds how many executions run steps at the same time. A paused
// execution (waiting for a date, a call or a person) gives its slot back,
// so any number of them may wait without stopping the others from running.
type slots struct {
	free chan struct{}
	mu   sync.Mutex
	held map[string]*slotHold
}

// slotHold is what one execution holds: its slots (one, or for a moment
// more when two branches come back from a pause together) and how many of
// its steps are paused.
type slotHold struct {
	tokens  int
	waiting int
}

func newSlots(n int) *slots {
	s := &slots{free: make(chan struct{}, n), held: map[string]*slotHold{}}
	for i := 0; i < n; i++ {
		s.free <- struct{}{}
	}
	return s
}

// acquire takes a slot, or reports false when ctx ends first.
func (s *slots) acquire(ctx context.Context) bool {
	select {
	case <-s.free:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *slots) release() { s.free <- struct{}{} }

// begin records that an execution starts with the slot just acquired.
func (s *slots) begin(id string) {
	s.mu.Lock()
	s.held[id] = &slotHold{tokens: 1}
	s.mu.Unlock()
}

// join records an execution that goes on after a restart: it holds no slot
// until a pause of it ends.
func (s *slots) join(id string) {
	s.mu.Lock()
	s.held[id] = &slotHold{}
	s.mu.Unlock()
}

// end gives back whatever the execution still holds.
func (s *slots) end(id string) {
	s.mu.Lock()
	h := s.held[id]
	delete(s.held, id)
	s.mu.Unlock()
	if h == nil {
		return
	}
	for i := 0; i < h.tokens; i++ {
		s.release()
	}
}

// pause is called when a step of the execution starts waiting: the first
// one gives the slot back.
func (s *slots) pause(id string) {
	s.mu.Lock()
	h := s.held[id]
	give := 0
	if h != nil {
		h.waiting++
		give, h.tokens = h.tokens, 0
	}
	s.mu.Unlock()
	for i := 0; i < give; i++ {
		s.release()
	}
}

// resume is called when a step stops waiting: when it was the last one
// paused, the execution takes a slot again before it goes on (it goes on
// without one when ctx ends, which is a run being stopped).
func (s *slots) resume(ctx context.Context, id string) {
	s.mu.Lock()
	h := s.held[id]
	need := false
	if h != nil {
		h.waiting--
		need = h.waiting == 0 && h.tokens == 0
	}
	s.mu.Unlock()
	if !need || !s.acquire(ctx) {
		return
	}
	s.mu.Lock()
	if s.held[id] == h {
		h.tokens++
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	s.release()
}
