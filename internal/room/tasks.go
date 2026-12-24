package room

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"capivaraflow/internal/agent"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
)

// TaskRunner runs an approved task (the workflow assistant).
type TaskRunner interface {
	// Run starts the task in the background and calls done with the
	// assistant's final text, or why it failed. It returns the conversation
	// the task runs in.
	Run(ctx context.Context, t TaskRun, done func(text string, err error)) (string, error)
	// Stop cancels a running task's conversation.
	Stop(conversationID string)
	// Pending lists the approvals and questions a task's conversation waits on.
	Pending(conversationID string) []map[string]any
}

// TaskRun is what a task runner needs.
type TaskRun struct {
	User       domain.User // who approved it: the assistant acts for them
	Room       domain.Room
	Task       domain.RoomTask
	Assignee   domain.RoomParticipant
	WorkflowID string
	// Prompt and Title, when set, replace the task's own wording: a
	// workflow room's agents answer the room through the same runner.
	Prompt string
	Title  string
}

// TaskStore is what tasks persist besides the room's messages.
type TaskStore interface {
	CreateRoomTask(ctx context.Context, workspaceID string, t *domain.RoomTask) error
	RoomTasks(ctx context.Context, roomID string) ([]domain.RoomTask, error)
	Workflow(ctx context.Context, workspaceID, id string) (domain.Workflow, error)
}

// NewTask is a task as a person proposes it.
type NewTask struct {
	MessageID  string `json:"messageId,omitempty"`
	AssigneeID string `json:"assigneeId"`
	Scope      string `json:"scope"`
	WorkflowID string `json:"workflowId,omitempty"`
}

// CreateTask records a task for one agent. It runs nothing: a task runs
// only when someone allowed approves it (Approve).
func (s *Service) CreateTask(ctx context.Context, ts TaskStore, user domain.User, room domain.Room, in NewTask) (domain.RoomTask, error) {
	scope := strings.TrimSpace(in.Scope)
	if scope == "" {
		return domain.RoomTask{}, domain.Invalid("scope", "say what the task is")
	}
	if len(scope) > domain.RoomScopeMax {
		return domain.RoomTask{}, domain.Invalid("scope", "the scope is too long (8,000 characters at most)")
	}
	agents, err := s.Store.RoomParticipants(ctx, room.ID)
	if err != nil {
		return domain.RoomTask{}, err
	}
	found := false
	for _, a := range agents {
		found = found || a.ID == in.AssigneeID
	}
	if !found {
		return domain.RoomTask{}, domain.Invalid("assigneeId", "choose an agent of this room")
	}
	if in.MessageID != "" {
		if _, err := s.Store.RoomMessage(ctx, room.ID, in.MessageID); err != nil {
			return domain.RoomTask{}, domain.Invalid("messageId", "not a message of this room")
		}
	}
	if in.WorkflowID == "" {
		// A workflow room's tasks work on its workflow.
		in.WorkflowID = room.WorkflowID
	}
	if in.WorkflowID != "" {
		if _, err := ts.Workflow(ctx, room.WorkspaceID, in.WorkflowID); err != nil {
			return domain.RoomTask{}, domain.Invalid("workflowId", "not a workflow of this workspace")
		}
	}
	t := domain.RoomTask{RoomID: room.ID, MessageID: in.MessageID, AssigneeID: in.AssigneeID, Scope: scope,
		WorkflowID: in.WorkflowID, State: domain.TaskAssigned, CreatedBy: user.ID}
	if err := ts.CreateRoomTask(ctx, room.WorkspaceID, &t); err != nil {
		return domain.RoomTask{}, err
	}
	s.Bus.Publish(Topic(room.ID), "room.task", t)
	return t, nil
}

// Approve records the approval of a task and, when it names a workflow,
// runs it: only the assignee works on it, through the workflow assistant in
// Ask mode, and its result comes back to the room as the assignee's message.
// The caller checks that user may approve (the room's creator or an
// administrator); nothing written in the room can approve a task.
func (s *Service) Approve(ctx context.Context, user domain.User, room domain.Room, taskID string) (domain.RoomTask, error) {
	t, err := s.Store.RoomTask(ctx, room.ID, taskID)
	if err != nil {
		return domain.RoomTask{}, err
	}
	if t.State != domain.TaskAssigned || t.ApprovedBy != "" {
		return domain.RoomTask{}, fmt.Errorf("%w: this task was already approved", domain.ErrConflict)
	}
	t.ApprovedBy = user.ID
	if t.WorkflowID == "" || s.Tasks == nil {
		// Nothing can run it yet: it stays assigned, now approved.
		if err := s.Store.UpdateRoomTask(ctx, t); err != nil {
			return domain.RoomTask{}, err
		}
		s.Bus.Publish(Topic(room.ID), "room.task", t)
		return t, nil
	}
	agents, err := s.Store.RoomParticipants(ctx, room.ID)
	if err != nil {
		return domain.RoomTask{}, err
	}
	var assignee *domain.RoomParticipant
	for i := range agents {
		if agents[i].ID == t.AssigneeID {
			assignee = &agents[i]
		}
	}
	if assignee == nil {
		return domain.RoomTask{}, domain.Invalid("assigneeId", "the assignee is no longer in the room")
	}
	if err := s.acknowledge(ctx, &room, []domain.RoomParticipant{*assignee}, true); err != nil {
		return domain.RoomTask{}, err
	}
	a := *assignee
	saved := make(chan struct{})
	if !s.claimOrQueue(queuedTask{user: user, room: room, task: t, assignee: a, saved: saved}) {
		// Another task works on this workflow: this one waits its turn.
		defer close(saved)
		t.State = domain.TaskQueued
		if err := s.Store.UpdateRoomTask(ctx, t); err != nil {
			return domain.RoomTask{}, err
		}
		s.Bus.Publish(Topic(room.ID), "room.task", t)
		return t, nil
	}
	t, err = s.startTask(ctx, user, room, t, a)
	if err != nil {
		s.releaseWorkflow(t.WorkflowID)
	}
	return t, err
}

type queuedTask struct {
	user     domain.User
	room     domain.Room
	task     domain.RoomTask
	assignee domain.RoomParticipant
	// saved is closed once the task is stored as queued: its turn may come
	// before that.
	saved chan struct{}
}

// claimOrQueue makes a task the one working on its workflow, or, when
// another already is, the last one waiting for it. Both are one step: the
// other task may be finishing right now.
func (s *Service) claimOrQueue(q queuedTask) bool {
	workflowID := q.task.WorkflowID
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.working == nil {
		s.working, s.queue = map[string]string{}, map[string][]queuedTask{}
	}
	if cur, ok := s.working[workflowID]; ok && cur != q.task.ID {
		s.queue[workflowID] = append(s.queue[workflowID], q)
		return false
	}
	s.working[workflowID] = q.task.ID
	return true
}

// releaseWorkflow frees a workflow and starts the next approved task
// waiting for it, if any (one whose room still exists).
func (s *Service) releaseWorkflow(workflowID string) {
	for {
		s.mu.Lock()
		delete(s.working, workflowID)
		q := s.queue[workflowID]
		if len(q) == 0 {
			s.mu.Unlock()
			return
		}
		next := q[0]
		s.queue[workflowID] = q[1:]
		s.working[workflowID] = next.task.ID
		s.mu.Unlock()
		<-next.saved
		ctx := context.Background()
		cur, err := s.Store.RoomTask(ctx, next.room.ID, next.task.ID)
		if err != nil || cur.State != domain.TaskQueued {
			continue // deleted, or no longer waiting
		}
		if _, err := s.startTask(ctx, next.user, next.room, cur, next.assignee); err != nil {
			cur.State, cur.Error = domain.TaskFailed, err.Error()
			_ = s.Store.UpdateRoomTask(ctx, cur)
			s.Bus.Publish(Topic(next.room.ID), "room.task", cur)
			continue
		}
		return
	}
}

// Queued reports whether a task waits in this process's queue (a restart
// empties it; such tasks are approved again).
func (s *Service) Queued(taskID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, q := range s.queue {
		for _, x := range q {
			if x.task.ID == taskID {
				return true
			}
		}
	}
	return false
}

// startTask runs an approved task through the task runner.
func (s *Service) startTask(ctx context.Context, user domain.User, room domain.Room, t domain.RoomTask, a domain.RoomParticipant) (domain.RoomTask, error) {
	t.State = domain.TaskRunning
	// A task may finish before it is stored as running: its result waits,
	// or it would be written over.
	saved := make(chan struct{})
	defer close(saved)
	conv, err := s.Tasks.Run(ctx, TaskRun{User: user, Room: room, Task: t, Assignee: a, WorkflowID: t.WorkflowID},
		func(text string, err error) {
			go func() {
				<-saved
				s.finishTask(room, t, a, text, err)
			}()
		})
	if err != nil {
		return t, err
	}
	t.ConversationID = conv
	if err := s.Store.UpdateRoomTask(ctx, t); err != nil {
		return t, err
	}
	s.Bus.Publish(Topic(room.ID), "room.task", t)
	return t, nil
}

// finishTask brings a task's result back to the room.
func (s *Service) finishTask(room domain.Room, t domain.RoomTask, a domain.RoomParticipant, text string, err error) {
	ctx := context.Background()
	if cur, gerr := s.Store.RoomTask(ctx, room.ID, t.ID); gerr == nil {
		t.ConversationID = cur.ConversationID
	} else {
		if t.WorkflowID != "" {
			go s.releaseWorkflow(t.WorkflowID)
		}
		return // the room was deleted meanwhile
	}
	m := domain.RoomMessage{RoomID: room.ID, AuthorKind: domain.RoomAuthorAgent, AuthorID: a.ID, AuthorName: a.Name,
		Model: a.Model, Kind: domain.RoomKindTask, TaskID: t.ID, ReplyTo: t.MessageID, State: domain.RoomAnswered,
		Text: cut(strings.TrimSpace(text), 6000)}
	t.State = domain.TaskDone
	if err != nil {
		t.State, t.Error = domain.TaskFailed, err.Error()
		m.State, m.Error = domain.RoomFailed, err.Error()
	}
	if m.Text == "" && err == nil {
		m.Text = "(the assistant finished without a written answer)"
	}
	if aerr := s.add(ctx, room, &m); aerr == nil {
		t.ResultMessageID = m.ID
	}
	if uerr := s.Store.UpdateRoomTask(ctx, t); uerr != nil && s.Log != nil {
		s.Log.Warn("room task", "room", room.ID, "error", uerr)
	}
	s.Bus.Publish(Topic(room.ID), "room.task", t)
	if t.WorkflowID != "" {
		go s.releaseWorkflow(t.WorkflowID)
	}
}

// AgentTasks runs tasks with the workflow assistant.
type AgentTasks struct {
	Agent *agent.Agent
	Store interface {
		Workflow(ctx context.Context, workspaceID, id string) (domain.Workflow, error)
		CreateRoomConversation(ctx context.Context, wf domain.Workflow, roomID, title, userID string) (domain.Conversation, error)
		Messages(ctx context.Context, conversationID string) ([]domain.Message, error)
	}
}

// Run starts the assistant on the task's workflow, in a conversation of its
// own, in Ask mode, with the assignee's provider and model and the approved
// scope as the only prompt. Its approvals and questions go to the room's
// event stream, and only the room's creator or an administrator may answer
// them.
func (at AgentTasks) Run(ctx context.Context, t TaskRun, done func(string, error)) (string, error) {
	wf, err := at.Store.Workflow(ctx, t.Room.WorkspaceID, t.WorkflowID)
	if err != nil {
		return "", err
	}
	title := "Room task: " + oneLine(t.Task.Scope, 80)
	if t.Title != "" {
		title = t.Title
	}
	conv, err := at.Store.CreateRoomConversation(ctx, wf, t.Room.ID, title, t.User.ID)
	if err != nil {
		return "", err
	}
	prompt := fmt.Sprintf("A task from the room %q, assigned to you (%s) and approved by %s:\n\n%s",
		t.Room.Name, t.Assignee.Name, t.User.Name, t.Task.Scope)
	if t.Prompt != "" {
		prompt = t.Prompt
	}
	opts := agent.Options{Mode: domain.AgentAsk, ProviderID: t.Assignee.ProviderID, Model: t.Assignee.Model,
		Topic: Topic(t.Room.ID), ApproveBy: t.Room.CreatedBy}
	opts.OnDone = func(err error) {
		text := ""
		if msgs, merr := at.Store.Messages(context.Background(), conv.ID); merr == nil {
			text = lastText(msgs)
		}
		done(text, err)
	}
	if _, err := at.Agent.Send(t.User, wf, conv, prompt, opts); err != nil {
		return "", err
	}
	return conv.ID, nil
}

// Stop cancels a task's conversation.
func (at AgentTasks) Stop(conversationID string) { at.Agent.Stop(conversationID) }

// Pending lists what a task's conversation waits on.
func (at AgentTasks) Pending(conversationID string) []map[string]any {
	return at.Agent.PendingConversation(conversationID)
}

// lastText is the assistant's text after the last message of the person.
func lastText(msgs []domain.Message) string {
	var out []string
	for _, m := range msgs {
		if m.Role == "user" {
			// A turn of tool results is a user message too; only a person's
			// text starts over.
			if strings.Contains(string(m.Parts), `"type":"text"`) && !strings.Contains(string(m.Parts), `"tool_result"`) {
				out = nil
			}
			continue
		}
		out = append(out, partsText(m.Parts)...)
	}
	return strings.Join(out, "\n\n")
}

func partsText(raw []byte) []string {
	var parts []llm.Part
	if json.Unmarshal(raw, &parts) != nil {
		return nil
	}
	var out []string
	for _, p := range parts {
		if p.Type == "text" && !p.Hidden && strings.TrimSpace(p.Text) != "" {
			out = append(out, p.Text)
		}
	}
	return out
}

// SettleTasks puts back tasks that waited in a queue lost to a restart:
// they are assigned again and need a new approval.
func (s *Service) SettleTasks(ctx context.Context, room domain.Room, tasks []domain.RoomTask) []domain.RoomTask {
	for i, t := range tasks {
		if t.State == domain.TaskQueued && !s.Queued(t.ID) {
			t.State, t.ApprovedBy = domain.TaskAssigned, ""
			if s.Store.UpdateRoomTask(ctx, t) == nil {
				tasks[i] = t
				s.Bus.Publish(Topic(room.ID), "room.task", t)
			}
		}
	}
	return tasks
}
