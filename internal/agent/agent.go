// Package agent implements the workflow-building harness: an LLM loop with
// tools that read and change the workflow graph, run it and talk to the user.
package agent

import (
	"capivaraflow/internal/media"
	"capivaraflow/internal/userdata"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/engine"
	"capivaraflow/internal/eventbus"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/store"
)

// Providers resolves the model used for a workspace (llm.Manager).
type Providers interface {
	Get(ctx context.Context, workspaceID, id string) (llm.Provider, llm.Info, error)
}

// Store is what the agent persists and reads.
type Store interface {
	Workflow(ctx context.Context, workspaceID, id string) (domain.Workflow, error)
	CreateWorkflow(ctx context.Context, w *domain.Workflow) error
	DefaultProject(ctx context.Context, workspaceID string) (domain.Project, error)
	SaveWorkflowGraph(ctx context.Context, id string, expectedRev int, g domain.Graph) (int, error)
	UpdateWorkflowMeta(ctx context.Context, id, name, desc string) error
	AddMessage(ctx context.Context, m *domain.Message) error
	Messages(ctx context.Context, conversationID string) ([]domain.Message, error)
	TruncateConversation(ctx context.Context, conversationID, fromMessageID string) error
	ListCredentials(ctx context.Context, workspaceID string) ([]domain.Credential, error)
	ListWorkflows(ctx context.Context, workspaceID, projectID string) ([]store.WorkflowSummary, error)
	WorkflowNames(ctx context.Context, workspaceID string) (domain.Names, error)
	Credential(ctx context.Context, workspaceID, id string) (domain.Credential, error)
	Execution(ctx context.Context, workspaceID, id string) (domain.Execution, error)
	ListExecutions(ctx context.Context, f store.ExecutionFilter) ([]store.ExecutionSummary, error)
	Audit(ctx context.Context, ev domain.AuditEvent) error
	ListApps(ctx context.Context, workspaceID string) ([]domain.App, error)
	App(ctx context.Context, workspaceID, idOrSlug string) (domain.App, error)
	SaveApp(ctx context.Context, a domain.App) (domain.App, error)
	ListProjects(ctx context.Context, workspaceID string) ([]store.ProjectSummary, error)
	CreateProject(ctx context.Context, p *domain.Project) error
	StartAgentTurn(ctx context.Context, t *domain.AgentTurn) error
	EndAgentTurn(ctx context.Context, id string, status domain.TurnStatus, errText, reason string) error
	AgentTurns(ctx context.Context, conversationID string, limit int) ([]domain.AgentTurn, error)
}

// Options are chosen by the user per message.
type Options struct {
	Mode       domain.AgentMode `json:"mode"`
	ProviderID string           `json:"providerId"`
	Model      string           `json:"model"`
	// Effort is how much the model reasons before answering: low, medium,
	// high or max; empty uses high. Models that cannot reason ignore it.
	Effort string `json:"effort,omitempty"`
	// Subagents picks the model of each subagent role; empty uses the assistant's.
	Subagents map[string]SubagentModel `json:"subagents,omitempty"`
	// Page is the screen the person talks from, for the workspace assistant
	// (no workflow open): what "this app" or "this table" means.
	Page *Page `json:"page,omitempty"`
	// TimeZone is that of whoever writes (America/Sao_Paulo), so "at 8" is
	// their 8 o'clock; empty or unknown: the server's clock is all there is.
	TimeZone string `json:"timezone,omitempty"`

	// Set by the server for a room's task, never read from a request.
	// Topic receives the turn's agent.* events instead of the workflow's
	// topic (the editor of the workflow keeps its own conversation);
	// ApproveBy is the only person besides workspace administrators who may
	// answer the turn's approvals and questions; OnDone is called when the
	// turn ends.
	Topic     string      `json:"-"`
	ApproveBy string      `json:"-"`
	OnDone    func(error) `json:"-"`
}

// Page is where the person is in the panel: a kind (app, table, infra,
// workflows…), the id and name of what is open, and the address.
type Page struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	Path string `json:"path,omitempty"`
}

// SubagentModel is the provider and model chosen for a subagent role.
type SubagentModel struct {
	ProviderID string `json:"providerId"`
	Model      string `json:"model"`
}

// Answer resolves a pending interaction.
type Answer struct {
	Approved bool           `json:"approved"`
	Answers  map[string]any `json:"answers,omitempty"`
	Message  string         `json:"message,omitempty"`
	// ManagesConnections says the person who answered may manage the
	// workspace's connections. Set by the server from their role, never read
	// from the request.
	ManagesConnections bool `json:"-"`
	// UserID and Admin say who answered (Admin: may manage the workspace's
	// members). Set by the server, never read from the request.
	UserID string `json:"-"`
	Admin  bool   `json:"-"`
}

type interaction struct {
	id          string
	workflowID  string
	workspaceID string
	convID      string
	approveBy   string // when set: only this user or an administrator answers
	room        bool   // a room task's interaction, not the editor's
	payload     map[string]any
	ch          chan Answer
}

// Agent runs conversations.
type Agent struct {
	store  Store
	eng    *engine.Engine
	llm    Providers
	bus    *eventbus.Bus
	log    *slog.Logger
	mu     sync.Mutex
	runs   map[string]context.CancelFunc // conversation id -> cancel
	asks   map[string]*interaction
	maxIts int
	appMu  sync.Mutex             // one change of an app at a time: a page is read, changed and written back
	mcp    map[string]*mcpBinding // MCP token -> run, for external agents
	mcpURL string
	// publicURL says where people reach this server now; links are built on it.
	publicURL func() string
	data      *userdata.Store // the workspaces' tables; nil: none
	media     MediaLister
	infra     Infra // containers, domains and jobs; nil: none
	// remote is the link to the assistant process; nil: turns run here.
	remote *Assistants
}

// SetAssistants has turns run in the assistant process whenever one is
// connected.
func (a *Agent) SetAssistants(s *Assistants) { a.remote = s }

// MediaLister lists the pictures a workspace uploaded for its apps.
type MediaLister interface {
	List(ctx context.Context, workspaceID string) ([]media.Item, error)
}

// SetMedia gives the assistant the workspaces' pictures.
func (a *Agent) SetMedia(m MediaLister) { a.media = m }

// SetUserData gives the assistant the workspaces' tables.
func (a *Agent) SetUserData(d *userdata.Store) { a.data = d }

// New creates an agent.
func New(store Store, eng *engine.Engine, mgr Providers, bus *eventbus.Bus, log *slog.Logger) *Agent {
	return &Agent{store: store, eng: eng, llm: mgr, bus: bus, log: log, runs: map[string]context.CancelFunc{},
		asks: map[string]*interaction{}, maxIts: 60, mcp: map[string]*mcpBinding{}}
}

// run carries the state of one agent turn.
type run struct {
	extKind   string // provider kind of an external agent turn (codex, claudecode, antigravity, opencode)
	a         *Agent
	ctx       context.Context
	user      domain.User
	wsID      string
	wfID      string // the workflow the conversation is about; "" for the workspace assistant (see flow)
	conv      domain.Conversation
	opts      Options
	topic     string
	inspected map[string]bool
	// Steps added without a name of their own in this turn (id -> the name
	// they got from their type), and which operations of the last patch did.
	unnamed    map[string]string
	unnamedOps map[int]bool
	pausedTest string      // a test run of this turn that waits for somebody
	did        *turnWork   // what the turn did, for the look over it before it ends
	request    string      // what the person wrote to start the turn
	guideRead  atomic.Bool // the app guide was given in this turn
	siteMu     sync.Mutex
	site       *siteOwed                  // a site this turn began and did not finish
	siteDone   map[string]map[string]bool // by app, the addresses of the pages of a site this turn wrote
	openMu     sync.Mutex
	opened     string    // the workflow the workspace assistant has open
	place      string    // the project this turn made or named last
	asked      []string  // what the person asked so far, while the workflow is unnamed
	sub        *subState // set when this run is a subagent
	subMu      sync.Mutex
	subMeta    map[string]json.RawMessage // delegate_task call id -> subagent record
}

// Busy reports whether a conversation has an active turn.
func (a *Agent) Busy(convID string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.runs[convID]
	return ok
}

// LastError says why the conversation's last turn did not end well ("" when
// it did, or while one is running). It is read from the stored turns, so it
// outlives a restart.
func (a *Agent) LastError(convID string) string {
	turns := a.Turns(convID, 1)
	if len(turns) == 0 {
		return ""
	}
	switch turns[0].Status {
	case domain.TurnFailed, domain.TurnInterrupted:
		return turns[0].Error
	}
	return ""
}

// Turns lists the conversation's last turns, newest first: when each began
// and ended, how, and why.
func (a *Agent) Turns(convID string, limit int) []domain.AgentTurn {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	turns, err := a.store.AgentTurns(ctx, convID, limit)
	if err != nil {
		a.log.Warn("reading the assistant's turns", "conversation", convID, "error", err)
	}
	return turns
}

// endTurn stores how a turn ended. The turn's own context may be cancelled
// by then, so it uses one of its own.
func (a *Agent) endTurn(id string, err error) {
	if id == "" {
		return
	}
	status, text, reason := domain.TurnDone, "", ""
	switch {
	case errors.Is(err, context.Canceled):
		status = domain.TurnStopped
	case err != nil:
		status, text, reason = domain.TurnFailed, err.Error(), llm.Problem(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := a.store.EndAgentTurn(ctx, id, status, text, reason); err != nil {
		a.log.Warn("storing how the assistant's turn ended", "turn", id, "error", err)
	}
}

// Send stores the user's message and starts the agent loop in background.
func (a *Agent) Send(user domain.User, wf domain.Workflow, conv domain.Conversation, text string, opts Options) (domain.Message, error) {
	return a.SendFrom(user, wf, conv, "", text, opts)
}

// SendFrom sends a message in the place of an earlier one of the person
// (replaceFrom, a message id): that message and everything after it leave
// the conversation first. It is how a message is edited and how an answer
// is asked for again. What the assistant already built stays on the
// canvas; only the conversation goes back. Empty replaceFrom appends.
func (a *Agent) SendFrom(user domain.User, wf domain.Workflow, conv domain.Conversation, replaceFrom, text string, opts Options) (domain.Message, error) {
	var msg domain.Message
	err := a.start(user, wf, conv, opts, func(r *run) error {
		if replaceFrom != "" {
			msgs, err := a.store.Messages(r.ctx, conv.ID)
			if err != nil {
				return err
			}
			found := false
			for _, m := range msgs {
				if m.ID == replaceFrom {
					found = m.Role == "user"
				}
			}
			if !found {
				return domain.Invalid("replaceFrom", "not a message of yours in this conversation")
			}
			if err := a.store.TruncateConversation(r.ctx, conv.ID, replaceFrom); err != nil {
				return err
			}
		}
		// The context note is stored with the message so history stays
		// append-only (keeps the prompt cache and replayed thinking valid).
		r.reopen()
		parts := []llm.Part{{Type: "text", Text: text}, {Type: "text", Text: r.contextNote(), Hidden: true}}
		r.request = text
		// While nobody has named the workflow, each message the person sends
		// tries to name it from what they asked so far (a first "hi" says
		// nothing yet; the next message may).
		var asked []string
		if replaceFrom == "" && wf.ID != "" && Unnamed(wf.Name) {
			if before, err := a.store.Messages(r.ctx, conv.ID); err == nil {
				asked = userTexts(before)
			}
			asked = append(asked, text)
		}
		var err error
		msg, err = a.persist(r.ctx, conv.ID, "user", parts, "", "", llm.Usage{})
		if err == nil && len(asked) > 0 {
			r.asked = asked
			go r.nameWorkflow(asked, false)
		}
		return err
	}, (*run).loop)
	return msg, err
}

// Compact summarises the conversation now, in background, with the model
// in opts; focus says what the summary must keep in detail.
func (a *Agent) Compact(user domain.User, wf domain.Workflow, conv domain.Conversation, focus string, opts Options) error {
	return a.start(user, wf, conv, opts, nil, func(r *run) error { return r.compactNow(focus) })
}

// start marks the conversation busy, runs prepare in the caller and then
// work in background, publishing agent.started and agent.finished.
func (a *Agent) start(user domain.User, wf domain.Workflow, conv domain.Conversation, opts Options, prepare, work func(*run) error) error {
	if !opts.Mode.Valid() {
		opts.Mode = domain.AgentAuto
	}
	if !validEffort(opts.Effort) {
		return domain.Invalid("effort", "use off, low, medium, high or max")
	}
	if a.eng != nil && a.eng.Draining() {
		return domain.ErrUnavailable
	}
	// A provider that no longer exists is refused here, before the message
	// is kept and the turn starts: the person gets the answer at once.
	if opts.ProviderID != "" && a.llm != nil {
		if _, _, err := a.llm.Get(context.Background(), wf.WorkspaceID, opts.ProviderID); errors.Is(err, llm.ErrProviderNotFound) {
			return domain.Invalid("providerId", "the chosen AI provider no longer exists: pick another one in the model menu")
		}
	}
	a.mu.Lock()
	if _, busy := a.runs[conv.ID]; busy {
		a.mu.Unlock()
		return fmt.Errorf("%w: the agent is still working on the previous message", domain.ErrConflict)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	a.runs[conv.ID] = cancel
	a.mu.Unlock()

	topic := eventbus.WorkflowTopic(wf.ID)
	if wf.ID == "" {
		topic = eventbus.ConversationTopic(conv.ID)
	}
	if opts.Topic != "" {
		topic = opts.Topic
	}
	r := &run{a: a, ctx: ctx, user: user, wsID: wf.WorkspaceID, wfID: wf.ID, conv: conv, opts: opts,
		topic: topic, inspected: map[string]bool{}, did: &turnWork{}}
	if prepare != nil {
		if err := prepare(r); err != nil {
			a.finishRun(conv.ID, nil)
			cancel()
			return err
		}
	}
	// The turn is stored as it starts and as it ends, so why it ended can be
	// read later (after a restart, after the next message).
	turn := domain.AgentTurn{WorkspaceID: wf.WorkspaceID, ConversationID: conv.ID, UserID: user.ID}
	if err := a.store.StartAgentTurn(ctx, &turn); err != nil {
		a.log.Warn("storing the assistant's turn", "conversation", conv.ID, "error", err)
		turn.ID = ""
	}
	go func() {
		defer cancel()
		a.bus.Publish(r.topic, "agent.started", map[string]any{"conversationId": conv.ID})
		err := work(r)
		if err == nil && len(r.asked) > 0 && r.wfID != "" {
			// Now the steps exist: a workflow still unnamed tries again.
			go r.nameWorkflow(r.asked, true)
		}
		payload := map[string]any{"conversationId": conv.ID}
		if err != nil && !errors.Is(err, context.Canceled) {
			a.log.Error("agent turn failed", "conversation", conv.ID, "error", err)
			payload["error"] = err.Error()
			if why := llm.Problem(err); why != "" {
				payload["reason"] = why
			}
		}
		if errors.Is(err, context.Canceled) {
			payload["stopped"] = true
		}
		a.endTurn(turn.ID, err)
		if opts.OnDone != nil {
			opts.OnDone(err)
		}
		a.finishRun(conv.ID, func() { a.bus.Publish(r.topic, "agent.finished", payload) })
	}()
	return nil
}

// Stop cancels the active turn of a conversation.
func (a *Agent) Stop(convID string) {
	a.mu.Lock()
	if c, ok := a.runs[convID]; ok {
		c()
	}
	for _, it := range a.asks {
		if it.convID != convID {
			continue
		}
		select {
		case it.ch <- Answer{Approved: false, Message: "stopped"}:
		default:
		}
	}
	a.mu.Unlock()
}

// Answering counts the conversations the assistant is answering right now.
func (a *Agent) Answering() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	// One waiting for a person (an approval, a question, a connection) may
	// wait for hours: a restart does not wait for it, as for a paused
	// execution.
	asking := map[string]bool{}
	for _, it := range a.asks {
		asking[it.convID] = true
	}
	n := 0
	for id := range a.runs {
		if !asking[id] {
			n++
		}
	}
	return n
}

// finishRun frees a conversation and says that its turn ended, in one go:
// whoever hears it may send the next message, and the next turn cannot begin
// before the end of this one was said.
func (a *Agent) finishRun(convID string, say func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.runs, convID)
	if say != nil {
		say()
	}
}

// Resolve answers a pending interaction (approval, question, credential).
func (a *Agent) Resolve(workspaceID, id string, ans Answer) error {
	a.mu.Lock()
	it, ok := a.asks[id]
	a.mu.Unlock()
	if !ok || it.workspaceID != workspaceID {
		return domain.ErrNotFound
	}
	if it.approveBy != "" && !ans.Admin && ans.UserID != it.approveBy {
		return fmt.Errorf("%w: only the person who asked or a workspace administrator may answer this", domain.ErrForbidden)
	}
	select {
	case it.ch <- ans:
		return nil
	default:
		return domain.ErrConflict
	}
}

// Pending returns interactions waiting for an answer on a workflow, so a
// reloaded page can show them again.
func (a *Agent) Pending(workflowID string) []map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []map[string]any{}
	for _, it := range a.asks {
		if it.workflowID == workflowID && !it.room {
			out = append(out, it.payload)
		}
	}
	return out
}

// PendingConversation returns the interactions waiting on one
// conversation (a room task's), so the room can show them again.
func (a *Agent) PendingConversation(convID string) []map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []map[string]any{}
	for _, it := range a.asks {
		if it.convID == convID {
			out = append(out, it.payload)
		}
	}
	return out
}

// ask publishes an interaction and waits for the user's answer.
func (r *run) ask(kind string, payload map[string]any) (Answer, error) {
	id := domain.NewID()
	payload["id"] = id
	payload["kind"] = kind
	payload["conversationId"] = r.conv.ID
	// The workspace assistant's conversation is about no workflow: a change
	// or a run it asks to make says which one it is of.
	if id := r.flow(); r.wfID == "" && id != "" && (kind == "patch" || kind == "run") {
		if wf, err := r.a.store.Workflow(r.ctx, r.wsID, id); err == nil {
			payload["workflow"] = map[string]any{"id": id, "name": wf.Name}
		}
	}
	// A room's task is answered by the room's creator; the workspace
	// assistant's conversation is the person's own, so are its questions.
	approveBy := r.opts.ApproveBy
	if approveBy == "" && r.wfID == "" {
		approveBy = r.user.ID
	}
	if approveBy != "" {
		payload["onlyBy"] = approveBy
	}
	it := &interaction{id: id, workflowID: r.wfID, workspaceID: r.wsID, convID: r.conv.ID, payload: payload, ch: make(chan Answer, 1),
		approveBy: approveBy, room: r.opts.Topic != ""}
	r.a.mu.Lock()
	r.a.asks[id] = it
	r.a.mu.Unlock()
	defer func() {
		r.a.mu.Lock()
		delete(r.a.asks, id)
		r.a.mu.Unlock()
		r.a.bus.Publish(r.topic, "agent.interaction.resolved", map[string]any{"id": id})
	}()
	r.a.bus.Publish(r.topic, "agent.interaction", payload)
	select {
	case ans := <-it.ch:
		return ans, nil
	case <-time.After(30 * time.Minute):
		return Answer{}, errors.New("the user did not answer in time")
	case <-r.ctx.Done():
		return Answer{}, r.ctx.Err()
	}
}

func (a *Agent) persist(ctx context.Context, convID, role string, parts []llm.Part, provider, model string, u llm.Usage) (domain.Message, error) {
	b, err := json.Marshal(parts)
	if err != nil {
		return domain.Message{}, err
	}
	m := &domain.Message{ConversationID: convID, Role: role, Parts: b, Provider: provider, Model: model,
		InputTokens: u.InputTokens, OutputTokens: u.OutputTokens}
	if err := a.store.AddMessage(ctx, m); err != nil {
		return domain.Message{}, err
	}
	return *m, nil
}

func (r *run) history() ([]llm.Message, error) {
	if r.sub != nil {
		return append([]llm.Message(nil), r.sub.mem...), nil
	}
	msgs, err := r.a.store.Messages(r.ctx, r.conv.ID)
	if err != nil {
		return nil, err
	}
	return buildHistory(msgs).models(), nil
}

func (r *run) contextNote() string {
	if r.wfID == "" {
		return r.workspaceNote()
	}
	wf, err := r.a.store.Workflow(r.ctx, r.wsID, r.wfID)
	if err != nil {
		return ""
	}
	names := make([]string, 0, len(wf.Graph.Nodes))
	for _, n := range wf.Graph.Nodes {
		names = append(names, fmt.Sprintf("%s (%s)", n.Name, n.Type))
	}
	nodesTxt := "empty canvas"
	if len(names) > 0 {
		nodesTxt = strings.Join(names, ", ")
	}
	published := "never published"
	if wf.PublishedVersionID != nil {
		published = "has a published version"
		if wf.Active {
			published += " and is active"
		}
	}
	server := ""
	if at := r.a.address(); at != "" {
		server = "; this server's address: " + at
	}
	return fmt.Sprintf("[context: mode=%s; workflow %q, revision %d, %s; nodes: %s; user: %s; now: %s%s]",
		r.opts.Mode, wf.Name, wf.Revision, published, nodesTxt, r.user.Name, r.clock(time.Now()), server)
}

// provider resolves a provider and model; an empty model is its default.
func (r *run) provider(providerID, model string) (llm.Provider, llm.Info, string, error) {
	provider, info, err := r.a.llm.Get(r.ctx, r.wsID, providerID)
	if err != nil {
		return nil, llm.Info{}, "", err
	}
	if model == "" {
		model = provider.DefaultModel()
	}
	return provider, info, model, nil
}

func (r *run) loop() error {
	providerID, model := r.opts.ProviderID, r.opts.Model
	if r.sub != nil && r.sub.providerID != "" {
		providerID, model = r.sub.providerID, r.sub.model
	}
	provider, info, model, err := r.provider(providerID, model)
	if err != nil {
		return err
	}
	if r.sub != nil {
		r.sub.modelLabel = info.Name
		if model != "" {
			r.sub.modelLabel = model
		}
		r.emit("agent.subagent.model", map[string]any{"model": r.sub.modelLabel})
	}
	if ext, ok := provider.(llm.ExternalAgent); ok {
		return r.external(ext, info, model)
	}
	l := &local{r: r, provider: provider, info: info, model: model}
	// With an assistant process connected, the loop runs there; this
	// process keeps the conversation and runs the tools. A subagent's loop
	// stays here (it lives inside a tool call), and so does any turn the
	// process cannot take.
	if rem := r.a.remote; rem != nil && r.sub == nil {
		if sp, ok := r.a.llm.(interface {
			Spec(ctx context.Context, workspaceID, id string) (llm.Spec, error)
		}); ok {
			if spec, err := sp.Spec(r.ctx, r.wsID, info.ID); err == nil {
				if started, err := rem.run(l, spec); started {
					return err
				}
			}
		}
	}
	return runTurn(l)
}

// call validates a tool call's input and dispatches it.
func (r *run) call(c llm.Part) (string, bool) {
	var input map[string]any
	if len(c.Input) > 0 {
		if err := json.Unmarshal(c.Input, &input); err != nil {
			return "INVALID_JSON: the tool input was not valid JSON. Send the call again.", true
		}
	}
	if input == nil {
		input = map[string]any{}
	}
	if problem := unwrapJSONText(r.tools(), c.Name, input); problem != "" {
		return problem, true
	}
	h, ok := r.handlers()[c.Name]
	if !ok {
		return "unknown tool " + c.Name, true
	}
	if c.Name == "delegate_task" || c.Name == "write_site" { // they tell how they are going
		input["_callId"] = c.ID
	}
	out, err := h(input)
	if err != nil {
		return err.Error(), true
	}
	if text, ok := out.(string); ok { // plain text, without the quotes of JSON
		return truncate(text, 30000), false
	}
	b, err := json.Marshal(out)
	if err != nil {
		return fmt.Sprint(out), false
	}
	return truncate(string(b), 30000), false
}

// unwrapJSONText fixes a common slip of models: a list or object sent as JSON text
// ("[{...}]" in quotes) where the tool's schema asks for an array or an object.
// Text that starts like one but is not valid JSON is not passed on: the tool
// would only say it got text, and the model would send the same again. What
// comes back then says where the JSON breaks.
func unwrapJSONText(tools []llm.Tool, name string, input map[string]any) string {
	var props map[string]any
	for _, t := range tools {
		if t.Name == name {
			props, _ = t.Schema["properties"].(map[string]any)
			break
		}
	}
	for k, v := range input {
		text, ok := v.(string)
		if !ok {
			continue
		}
		spec, _ := props[k].(map[string]any)
		want, _ := spec["type"].(string)
		text = strings.TrimSpace(text)
		var decoded any
		switch {
		case want == "array" && strings.HasPrefix(text, "["):
		case want == "object" && strings.HasPrefix(text, "{"):
		default:
			continue
		}
		if err := json.Unmarshal([]byte(text), &decoded); err != nil {
			where := ""
			var syn *json.SyntaxError
			if errors.As(err, &syn) && syn.Offset > 0 {
				from := max(int(syn.Offset)-40, 0)
				where = fmt.Sprintf(" near %q (character %d of %d)", text[from:min(int(syn.Offset), len(text))], syn.Offset, len(text))
			}
			return fmt.Sprintf("%s: send %s %s itself, not text in quotes. The text sent is also not valid JSON: %v%s. Check that every bracket opened is closed once, and send the call again.",
				k, "the", want, err, where)
		}
		input[k] = decoded
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) > n {
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		return s[:n] + "…[truncated]"
	}
	return s
}

// riskOf returns the highest risk among nodes that would really execute.
// acting is a step that changes something when it runs.
type acting struct {
	Step string     `json:"step"`
	Type string     `json:"type"`
	Kind string     `json:"-"` // the name of the type, in English
	Risk nodes.Risk `json:"risk"`
}

func riskOf(reg *nodes.Registry, g domain.Graph) (nodes.Risk, []acting) {
	risk := nodes.RiskRead
	var risky []acting
	for _, n := range g.Nodes {
		if n.Disabled || len(n.PinnedData) > 0 {
			continue
		}
		t, ok := reg.Get(n.Type)
		if !ok {
			continue
		}
		d := t.Descriptor()
		r := nodes.RiskFor(d, n)
		if r.Level() > risk.Level() {
			risk = r
		}
		if r.Level() > 0 {
			risky = append(risky, acting{Step: n.Name, Type: n.Type, Kind: d.DisplayName, Risk: r})
		}
	}
	return risk, risky
}

// coalescer batches streamed text into one event every deltaEvery.
type coalescer struct {
	emit  func(string, map[string]any)
	event string
	buf   strings.Builder
	last  time.Time
}

const deltaEvery = 40 * time.Millisecond

func newCoalescer(emit func(string, map[string]any), event string) *coalescer {
	return &coalescer{emit: emit, event: event, last: time.Now()}
}

func (c *coalescer) add(s string) {
	c.buf.WriteString(s)
	if time.Since(c.last) >= deltaEvery {
		c.flush()
	}
}

func (c *coalescer) flush() {
	if c.buf.Len() == 0 {
		return
	}
	c.emit(c.event, map[string]any{"text": c.buf.String()})
	c.buf.Reset()
	c.last = time.Now()
}

// emptyAnswer reports a model answer with nothing to show or do: no text
// and no tool call (thinking alone counts as nothing).
func emptyAnswer(resp *llm.Response) bool {
	if resp.StopReason == "refusal" {
		return false
	}
	for _, p := range resp.Message.Parts {
		if p.Type == "tool_call" || (p.Type == "text" && strings.TrimSpace(p.Text) != "") {
			return false
		}
	}
	return true
}
