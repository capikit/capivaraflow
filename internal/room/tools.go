package room

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
)

// answerWithTools answers for one agent of a workflow room as that
// workflow's assistant: in Ask mode, with the agent's provider and model,
// acting for the person who wrote. The agent decides from the conversation
// whether anything should change; every change it proposes waits for an
// approval in the room (from its creator or an administrator).
func (s *Service) answerWithTools(ctx context.Context, in roundInput, a domain.RoomParticipant, m domain.RoomMessage, req llm.Request) {
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	run := TaskRun{User: in.user, Room: in.room, Assignee: a, WorkflowID: in.room.WorkflowID,
		Prompt: toolPrompt(req), Title: "Room: " + a.Name}
	conv, err := s.Tasks.Run(ctx, run, func(text string, err error) { done <- result{text, err} })
	if err != nil {
		m.State, m.Error = domain.RoomFailed, err.Error()
		s.update(context.Background(), m)
		return
	}
	s.mu.Lock()
	if s.answering == nil {
		s.answering = map[string]map[string]bool{}
	}
	if s.answering[in.room.ID] == nil {
		s.answering[in.room.ID] = map[string]bool{}
	}
	s.answering[in.room.ID][conv] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.answering[in.room.ID], conv)
		s.mu.Unlock()
	}()
	var r result
	select {
	case r = <-done:
	case <-ctx.Done():
		s.Tasks.Stop(conv)
		r = <-done
		if r.err == nil {
			r.err = context.Canceled
		}
	}
	m.Text = cut(strings.TrimSpace(r.text), 6000)
	switch {
	case r.err != nil && (errors.Is(r.err, context.Canceled) || ctx.Err() != nil):
		m.State = domain.RoomStopped
	case r.err != nil:
		m.State, m.Error = domain.RoomFailed, r.err.Error()
	case m.Text == "":
		m.State, m.Text = domain.RoomAnswered, "(done, with nothing written)"
	default:
		m.State = domain.RoomAnswered
	}
	s.update(context.Background(), m)
}

// toolPrompt turns the room's request (its system prompt and the recent
// conversation) into the one prompt the assistant receives: the assistant
// keeps its own system prompt and tools.
func toolPrompt(req llm.Request) string {
	var b strings.Builder
	b.WriteString("<room>\n")
	b.WriteString(strings.TrimSpace(req.System))
	b.WriteString("\n</room>\n\n<conversation>\n")
	for _, msg := range req.Messages {
		for _, p := range msg.Parts {
			if p.Type != "text" || strings.TrimSpace(p.Text) == "" {
				continue
			}
			if msg.Role == "assistant" {
				fmt.Fprintf(&b, "[you]: %s\n\n", strings.TrimSpace(p.Text))
			} else {
				b.WriteString(strings.TrimSpace(p.Text) + "\n\n")
			}
		}
	}
	b.WriteString("</conversation>\n\nAnswer the room's last message as yourself.")
	return b.String()
}

// Answering lists the assistant conversations a room's agents are
// answering in right now (a workflow room's), for their pending approvals.
func (s *Service) Answering(roomID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for c := range s.answering[roomID] {
		out = append(out, c)
	}
	return out
}
