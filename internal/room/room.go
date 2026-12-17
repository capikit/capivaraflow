// Package room runs agent rooms: discussions where people and several AI
// agents talk, each agent with its own name, model and instruction. The
// rules that keep a room predictable live here:
//
//   - only a person's message (or "comment on proposals", "retry") starts a
//     round of answers; nothing an agent writes calls anyone;
//   - the agents of one round see the same history, without each other's
//     answers of that round, so their opinions are independent;
//   - agents have no tools in a room: they only write text;
//   - a round runs on the server, so closing or reloading the page neither
//     stops it nor starts it again.
//
// A task given to an agent runs the workflow assistant (internal/agent) only
// after the room's creator or a workspace administrator approves it.
package room

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
)

// Store is what rooms persist (implemented by internal/store).
type Store interface {
	Room(ctx context.Context, workspaceID, id string) (domain.Room, error)
	UpdateRoom(ctx context.Context, r domain.Room) error
	TouchRoom(ctx context.Context, roomID string) error
	RoomParticipants(ctx context.Context, roomID string) ([]domain.RoomParticipant, error)
	AddRoomMessage(ctx context.Context, workspaceID string, m *domain.RoomMessage) error
	UpdateRoomMessage(ctx context.Context, m domain.RoomMessage) error
	RoomMessage(ctx context.Context, roomID, id string) (domain.RoomMessage, error)
	RoomMessages(ctx context.Context, roomID string, before int64, limit int) ([]domain.RoomMessage, error)
	RoomDecisions(ctx context.Context, roomID string) ([]domain.RoomMessage, error)
	RoomTask(ctx context.Context, roomID, id string) (domain.RoomTask, error)
	UpdateRoomTask(ctx context.Context, t domain.RoomTask) error
}

// Providers resolves an AI provider of a workspace (llm.Manager).
type Providers interface {
	Get(ctx context.Context, workspaceID, id string) (llm.Provider, llm.Info, error)
}

// Topic is the event-bus topic of one room (its SSE stream).
func Topic(roomID string) string { return "room:" + roomID }

// Service runs the rounds of every room of the server.
type Service struct {
	Store     Store
	Providers Providers
	Bus       *eventbus.Bus
	Log       *slog.Logger
	// Parallel is how many agents on remote API providers answer at once
	// in a round; agents on local servers and CLI tools answer one at a time.
	Parallel int
	// answering holds the assistant conversations a workflow room's agents
	// are answering in, per room, so a reloaded room shows their approvals.
	answering map[string]map[string]bool
	// Tasks runs approved tasks (nil: tasks stay assigned).
	Tasks TaskRunner
	// Workflows summarises a workflow room's workflow for its agents
	// (nil: they get no summary).
	Workflows WorkflowSummarizer

	mu     sync.Mutex
	rounds map[string]*round // room id -> the round running in it
	// Tasks on a workflow run one at a time: the running task's id per
	// workflow, and the approved ones waiting their turn.
	working map[string]string
	queue   map[string][]queuedTask
	write   sync.Mutex // message numbering
}

type round struct {
	id     string
	cancel context.CancelFunc
}

// Busy reports whether a round is running in a room.
func (s *Service) Busy(roomID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.rounds[roomID]
	return ok
}

// Stop cancels the round running in a room. Answers already given stay;
// those not finished are marked stopped.
func (s *Service) Stop(roomID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rounds[roomID]
	if ok {
		r.cancel()
	}
	return ok
}

// ErrUnacknowledged is returned when a message would send the room's content
// to providers nobody confirmed for this room yet.
type ErrUnacknowledged struct{ Providers []string }

func (e *ErrUnacknowledged) Error() string {
	return "confirm that the room's content may go to these AI providers first: " + strings.Join(e.Providers, ", ")
}

func (e *ErrUnacknowledged) Unwrap() error { return domain.ErrConflict }

// Post is a person's message.
type Post struct {
	Text    string `json:"text"`
	ReplyTo string `json:"replyTo,omitempty"`
	// Acknowledge confirms that the providers this message calls may receive
	// the room's content (the panel shows them first).
	Acknowledge bool `json:"acknowledge,omitempty"`
}

// Posted is what a message did: the message, and the agents' answers it
// started (in state thinking), if any.
type Posted struct {
	Message domain.RoomMessage   `json:"message"`
	Answers []domain.RoomMessage `json:"answers"`
}

// Send stores a person's message and starts the round it calls for: the
// agents it @mentions; the author of the message it replies to when that is
// an agent; every agent for @all or @todos; and, with no mention at all,
// every agent or nobody (the room's setting). People mentioned are only
// highlighted.
func (s *Service) Send(ctx context.Context, user domain.User, room domain.Room, people []domain.RoomPerson, in Post) (Posted, error) {
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return Posted{}, domain.Invalid("text", "write a message")
	}
	if len(text) > domain.RoomMessageMax {
		return Posted{}, domain.Invalid("text", "the message is too long (20,000 characters at most)")
	}
	agents, err := s.Store.RoomParticipants(ctx, room.ID)
	if err != nil {
		return Posted{}, err
	}
	var quoted *domain.RoomMessage
	if in.ReplyTo != "" {
		q, err := s.Store.RoomMessage(ctx, room.ID, in.ReplyTo)
		if err != nil {
			return Posted{}, domain.Invalid("replyTo", "not a message of this room")
		}
		quoted = &q
	}
	m := domain.ParseMentions(text, agents, people)
	called := calledBy(m, agents, quoted, room.PlainCalls)
	if len(called) > 0 {
		if err := s.acknowledge(ctx, &room, called, in.Acknowledge); err != nil {
			return Posted{}, err
		}
	}
	msg := domain.RoomMessage{RoomID: room.ID, AuthorKind: domain.RoomAuthorPerson, AuthorID: user.ID, AuthorName: user.Name,
		Text: text, ReplyTo: in.ReplyTo, Kind: domain.RoomKindMessage, Mentions: append(append([]string{}, m.Agents...), m.People...)}
	if len(called) == 0 {
		if err := s.add(ctx, room, &msg); err != nil {
			return Posted{}, err
		}
		return Posted{Message: msg, Answers: []domain.RoomMessage{}}, nil
	}
	rd, err := s.claim(room.ID)
	if err != nil {
		return Posted{}, err
	}
	msg.RoundID = rd.id
	if err := s.add(ctx, room, &msg); err != nil {
		s.release(room.ID)
		return Posted{}, err
	}
	answers, err := s.startRound(ctx, user, room, rd, called, &msg, domain.RoomKindMessage, nil)
	return Posted{Message: msg, Answers: answers}, err
}

// calledBy says which agents a person's message calls, in the room's order.
func calledBy(m domain.Mentions, agents []domain.RoomParticipant, quoted *domain.RoomMessage, plain string) []domain.RoomParticipant {
	if m.All {
		return agents
	}
	ids := append([]string{}, m.Called...)
	if len(m.Agents) == 0 && quoted != nil && quoted.AuthorKind == domain.RoomAuthorAgent {
		ids = []string{quoted.AuthorID}
	}
	if len(ids) == 0 {
		// A message that names people (or someone unknown) is for them.
		if m.Any || plain == domain.RoomPlainNobody {
			return nil
		}
		return agents
	}
	// In the order they were named: "@Ana … @Bia" makes Ana answer first.
	var out []domain.RoomParticipant
	for _, id := range ids {
		if i := slices.IndexFunc(agents, func(a domain.RoomParticipant) bool { return a.ID == id }); i >= 0 {
			out = append(out, agents[i])
		}
	}
	return out
}

// Comment starts a round in which every agent answers the latest round's
// proposals once.
func (s *Service) Comment(ctx context.Context, user domain.User, room domain.Room, acknowledge bool) ([]domain.RoomMessage, error) {
	agents, err := s.Store.RoomParticipants(ctx, room.ID)
	if err != nil {
		return nil, err
	}
	if len(agents) == 0 {
		return nil, domain.Invalid("participants", "add an agent to the room first")
	}
	msgs, err := s.Store.RoomMessages(ctx, room.ID, 0, 200)
	if err != nil {
		return nil, err
	}
	proposals := false
	for _, m := range msgs {
		if m.AuthorKind == domain.RoomAuthorAgent && m.State == domain.RoomAnswered {
			proposals = true
		}
	}
	if !proposals {
		return nil, domain.Invalid("round", "there are no answers to comment on yet")
	}
	if err := s.acknowledge(ctx, &room, agents, acknowledge); err != nil {
		return nil, err
	}
	rd, err := s.claim(room.ID)
	if err != nil {
		return nil, err
	}
	return s.startRound(ctx, user, room, rd, agents, nil, domain.RoomKindComment, nil)
}

// Retry runs again one answer that failed or was stopped, with the context
// it had: only that agent is called.
func (s *Service) Retry(ctx context.Context, user domain.User, room domain.Room, messageID string, acknowledge bool) (domain.RoomMessage, error) {
	m, err := s.Store.RoomMessage(ctx, room.ID, messageID)
	if err != nil {
		return domain.RoomMessage{}, err
	}
	if m.AuthorKind != domain.RoomAuthorAgent || m.Kind == domain.RoomKindTask {
		return domain.RoomMessage{}, domain.Invalid("message", "only an agent's answer can be tried again")
	}
	if m.State != domain.RoomFailed && m.State != domain.RoomStopped {
		return domain.RoomMessage{}, domain.Invalid("message", "only an answer that failed or was stopped can be tried again")
	}
	agents, err := s.Store.RoomParticipants(ctx, room.ID)
	if err != nil {
		return domain.RoomMessage{}, err
	}
	i := slices.IndexFunc(agents, func(a domain.RoomParticipant) bool { return a.ID == m.AuthorID })
	if i < 0 {
		return domain.RoomMessage{}, domain.Invalid("message", "this agent is no longer in the room")
	}
	if err := s.acknowledge(ctx, &room, agents[i:i+1], acknowledge); err != nil {
		return domain.RoomMessage{}, err
	}
	rd, err := s.claim(room.ID)
	if err != nil {
		return domain.RoomMessage{}, err
	}
	rd.id = m.RoundID // the same round: the same context, without the others' answers
	out, err := s.startRound(ctx, user, room, rd, agents[i:i+1], nil, m.Kind, &m)
	if err != nil {
		return domain.RoomMessage{}, err
	}
	return out[0], nil
}

// acknowledge checks that every provider the agents use was confirmed for
// the room, recording them when the caller confirms now.
func (s *Service) acknowledge(ctx context.Context, room *domain.Room, agents []domain.RoomParticipant, confirm bool) error {
	var missing []string
	for _, a := range agents {
		if !slices.Contains(room.Acknowledged, a.ProviderID) && !slices.Contains(missing, a.ProviderID) {
			missing = append(missing, a.ProviderID)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	if !confirm {
		return &ErrUnacknowledged{Providers: missing}
	}
	room.Acknowledged = append(room.Acknowledged, missing...)
	if err := s.Store.UpdateRoom(ctx, *room); err != nil {
		return err
	}
	s.Bus.Publish(Topic(room.ID), "room.updated", *room)
	return nil
}

// claim marks a round as running in the room; one at a time.
func (s *Service) claim(roomID string) (*round, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rounds == nil {
		s.rounds = map[string]*round{}
	}
	if _, busy := s.rounds[roomID]; busy {
		return nil, fmt.Errorf("%w: the agents are still answering; wait or stop them first", domain.ErrConflict)
	}
	r := &round{id: domain.NewID(), cancel: func() {}}
	s.rounds[roomID] = r
	return r, nil
}

func (s *Service) release(roomID string) {
	s.mu.Lock()
	delete(s.rounds, roomID)
	s.mu.Unlock()
}

// add numbers and stores a message, and tells the room.
func (s *Service) add(ctx context.Context, room domain.Room, m *domain.RoomMessage) error {
	s.write.Lock()
	err := s.Store.AddRoomMessage(ctx, room.WorkspaceID, m)
	s.write.Unlock()
	if err != nil {
		return err
	}
	_ = s.Store.TouchRoom(ctx, room.ID)
	s.Bus.Publish(Topic(room.ID), "room.message", *m)
	return nil
}

func (s *Service) update(ctx context.Context, m domain.RoomMessage) {
	if err := s.Store.UpdateRoomMessage(ctx, m); err != nil && s.Log != nil {
		s.Log.Warn("room message", "room", m.RoomID, "error", err)
	}
	s.Bus.Publish(Topic(m.RoomID), "room.message", m)
}

// startRound writes a thinking answer for each agent (or reuses the one
// being retried) and answers them in the background. The history each agent
// gets is read now, once, so every agent of the round sees the same one.
func (s *Service) startRound(ctx context.Context, user domain.User, room domain.Room, rd *round, agents []domain.RoomParticipant,
	trigger *domain.RoomMessage, kind string, retry *domain.RoomMessage) ([]domain.RoomMessage, error) {
	answers := make([]domain.RoomMessage, 0, len(agents))
	if retry != nil {
		m := *retry
		m.Text, m.Error, m.State, m.InputTokens, m.OutputTokens = "", "", domain.RoomThinking, 0, 0
		s.update(ctx, m)
		answers = append(answers, m)
	} else {
		for _, a := range agents {
			m := domain.RoomMessage{RoomID: room.ID, AuthorKind: domain.RoomAuthorAgent, AuthorID: a.ID, AuthorName: a.Name,
				Model: a.Model, RoundID: rd.id, Kind: kind, State: domain.RoomThinking}
			if trigger != nil {
				m.ReplyTo = trigger.ID
			}
			if err := s.add(ctx, room, &m); err != nil {
				s.release(room.ID)
				return nil, err
			}
			answers = append(answers, m)
		}
	}
	history, err := s.Store.RoomMessages(ctx, room.ID, 0, 0)
	if err == nil {
		// What came before the answers of this round (or the one retried).
		cut := answers[0].Seq
		history = slices.DeleteFunc(history, func(m domain.RoomMessage) bool { return m.Seq >= cut })
	}
	var decisions []domain.RoomMessage
	if err == nil {
		decisions, err = s.Store.RoomDecisions(ctx, room.ID)
	}
	if err != nil {
		s.release(room.ID)
		return nil, err
	}
	// What the answers reply to: the person's message, and the message it
	// quotes; for a retry, what the first attempt had.
	var asked, quoted *domain.RoomMessage
	if trigger != nil {
		asked = trigger
	} else if retry != nil && retry.ReplyTo != "" {
		if q, err := s.Store.RoomMessage(ctx, room.ID, retry.ReplyTo); err == nil {
			asked = &q
		}
	}
	if asked != nil && asked.ReplyTo != "" {
		if q, err := s.Store.RoomMessage(ctx, room.ID, asked.ReplyTo); err == nil {
			quoted = &q
		}
	}
	all, err := s.Store.RoomParticipants(ctx, room.ID)
	if err != nil {
		s.release(room.ID)
		return nil, err
	}
	rctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	s.mu.Lock()
	rd.cancel = cancel
	s.mu.Unlock()
	s.Bus.Publish(Topic(room.ID), "room.round", map[string]any{"roundId": rd.id, "running": true})
	in := roundInput{room: room, roundID: rd.id, kind: kind, agents: all, history: history, decisions: decisions, quoted: quoted,
		user: user, tools: room.WorkflowID != "" && s.Tasks != nil}
	if room.WorkflowID != "" && s.Workflows != nil {
		in.workflow, _ = s.Workflows.Summary(ctx, room.WorkspaceID, room.WorkflowID)
	}
	go func() {
		defer cancel()
		defer func() {
			s.release(room.ID)
			s.Bus.Publish(Topic(room.ID), "room.round", map[string]any{"roundId": rd.id, "running": false})
		}()
		s.run(rctx, in, agents, answers)
	}()
	return answers, nil
}

type roundInput struct {
	room      domain.Room
	roundID   string
	kind      string
	agents    []domain.RoomParticipant // every agent of the room, for the prompt
	history   []domain.RoomMessage
	decisions []domain.RoomMessage
	quoted    *domain.RoomMessage
	workflow  string // a workflow room's read-only summary of its workflow
	// tools: a workflow room's agents answer as the workflow's assistant
	// (Ask mode, every change approved), acting for user, who wrote.
	tools bool
	user  domain.User
}

// run answers every called agent: those on remote API providers a few at a
// time (Parallel), the rest (local servers, CLI tools) one after another.
func (s *Service) run(ctx context.Context, in roundInput, agents []domain.RoomParticipant, answers []domain.RoomMessage) {
	type job struct {
		agent domain.RoomParticipant
		msg   domain.RoomMessage
		p     llm.Provider
		info  llm.Info
		err   error
	}
	var serial, remote []job
	for i, a := range agents {
		j := job{agent: a, msg: answers[i]}
		j.p, j.info, j.err = s.Providers.Get(ctx, in.room.WorkspaceID, a.ProviderID)
		// A workflow room's agents edit one graph: they answer one at a time.
		if j.err == nil && Remote(j.info.Kind) && !in.tools {
			remote = append(remote, j)
		} else {
			serial = append(serial, j)
		}
	}
	parallel := max(1, s.Parallel)
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	do := func(j job) {
		if j.err != nil {
			m := j.msg
			m.State, m.Error = domain.RoomFailed, j.err.Error()
			s.update(context.Background(), m)
			return
		}
		s.answer(ctx, in, j.agent, j.msg, j.p, j.info)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for _, j := range serial {
			do(j)
		}
	}()
	for _, j := range remote {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			do(j)
		}()
	}
	wg.Wait()
}

// Remote tells whether a provider kind is a hosted API that can take
// several calls at once. Local servers (Ollama, OpenAI-compatible servers
// such as llama.cpp) and CLI tools (Codex, OpenCode) answer one at a time.
func Remote(kind string) bool {
	switch kind {
	case "anthropic", "openai", "nvidia":
		return true
	}
	return false
}

// answer makes one agent's call and records its answer.
func (s *Service) answer(ctx context.Context, in roundInput, a domain.RoomParticipant, m domain.RoomMessage, p llm.Provider, info llm.Info) {
	model := a.Model
	if model == "" {
		model = p.DefaultModel()
	}
	m.Provider, m.Model = info.Kind, model
	if ctx.Err() != nil {
		m.State = domain.RoomStopped
		s.update(context.Background(), m)
		return
	}
	window := contextWindow(ctx, p, info.Kind, model)
	req := Build(in, a, window)
	req.Model = model
	if in.tools {
		s.answerWithTools(ctx, in, a, m, req)
		return
	}
	var mu sync.Mutex
	var text strings.Builder
	var pending strings.Builder
	last := time.Now()
	flush := func() {
		if pending.Len() > 0 {
			s.Bus.Publish(Topic(m.RoomID), "room.delta", map[string]any{"messageId": m.ID, "text": pending.String()})
			pending.Reset()
		}
		last = time.Now()
	}
	resp, err := llm.Retry(ctx, 3, func() (*llm.Response, bool, error) {
		started := false
		r, err := llm.StreamModels(ctx, p, req, func(ev llm.Event) {
			if ev.Type != "text_delta" {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			started = true
			text.WriteString(ev.Text)
			pending.WriteString(ev.Text)
			if time.Since(last) >= 40*time.Millisecond {
				flush()
			}
		})
		return r, started, err
	}, nil)
	mu.Lock()
	flush()
	partial := text.String()
	mu.Unlock()
	switch {
	case err != nil && (errors.Is(err, context.Canceled) || ctx.Err() != nil):
		m.State, m.Text = domain.RoomStopped, partial
	case err != nil:
		m.State, m.Text, m.Error = domain.RoomFailed, partial, err.Error()
	default:
		m.State, m.Text = domain.RoomAnswered, strings.TrimSpace(resp.Message.Text())
		m.InputTokens, m.OutputTokens = resp.Usage.InputTokens, resp.Usage.OutputTokens
		if m.Text == "" {
			m.State, m.Error = domain.RoomFailed, "the model answered with nothing"
		}
	}
	s.update(context.Background(), m)
}

// contextWindow is the model's window in tokens: asked from local servers,
// otherwise a safe value for the kind (the assistant uses the same).
func contextWindow(ctx context.Context, p llm.Provider, kind, model string) int {
	if cs, ok := p.(llm.ContextSizer); ok {
		if n := cs.ContextWindow(ctx, llm.FirstModel(model)); n > 0 {
			return n
		}
	}
	switch kind {
	case "anthropic":
		return 200000
	case "openai":
		return 272000
	}
	return 128000
}

// Settle marks as stopped the answers left thinking by a round that no
// longer runs (the server restarted during it). Reading a room never starts
// a call.
func (s *Service) Settle(ctx context.Context, msgs []domain.RoomMessage) []domain.RoomMessage {
	if len(msgs) == 0 || s.Busy(msgs[0].RoomID) {
		return msgs
	}
	for i, m := range msgs {
		if m.AuthorKind == domain.RoomAuthorAgent && m.State == domain.RoomThinking && m.Kind != domain.RoomKindTask {
			m.State = domain.RoomStopped
			_ = s.Store.UpdateRoomMessage(ctx, m)
			msgs[i] = m
		}
	}
	return msgs
}
