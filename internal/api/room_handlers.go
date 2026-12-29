package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/llm"
	"capivaraflow/internal/room"
)

// Agent rooms (internal/room). Every member of the workspace may read a
// room; members who may edit may write in it, mark decisions and propose
// tasks; only the room's creator and workspace administrators may change
// the room (name, setting, agents), delete it and approve tasks.

func (s *Server) loadRoom(w http.ResponseWriter, r *http.Request) (domain.Room, bool) {
	if s.Rooms == nil {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return domain.Room{}, false
	}
	rm, err := s.Store.Room(r.Context(), wsID(r), chi.URLParam(r, "rid"))
	if err != nil {
		s.fail(w, r, err)
		return rm, false
	}
	return rm, true
}

// managesRoom tells whether the caller may change the room: its creator or
// a workspace administrator (who may also edit).
func managesRoom(r *http.Request, rm domain.Room) bool {
	role, _ := r.Context().Value(ctxRole).(domain.Role)
	if !role.Can(domain.ActEdit) {
		return false
	}
	return role.Can(domain.ActManageMembers) || userFrom(r).ID == rm.CreatedBy
}

func (s *Server) needRoomManager(w http.ResponseWriter, r *http.Request, rm domain.Room) bool {
	if managesRoom(r, rm) {
		return true
	}
	writeError(w, http.StatusForbidden, "forbidden", "only the room's creator or a workspace administrator may do this")
	return false
}

func (s *Server) auditRoom(r *http.Request, action string, rm domain.Room, details map[string]any) {
	s.auditEvent(r, domain.AuditEvent{Action: action, Target: rm.ID, TargetName: rm.Name, ProjectID: rm.ProjectID, Details: details})
}

// roomFail answers a room error; an unconfirmed provider says which.
func (s *Server) roomFail(w http.ResponseWriter, r *http.Request, err error) {
	var ack *room.ErrUnacknowledged
	if errors.As(err, &ack) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]any{"code": "acknowledge", "message": ack.Error(), "providers": ack.Providers}})
		return
	}
	s.fail(w, r, err)
}

func (s *Server) roomPeople(r *http.Request) []domain.RoomPerson {
	ms, err := s.Store.ListMembers(r.Context(), wsID(r))
	if err != nil {
		return nil
	}
	out := make([]domain.RoomPerson, 0, len(ms))
	for _, m := range ms {
		if m.User != nil {
			out = append(out, domain.RoomPerson{ID: m.UserID, Name: m.User.Name})
		}
	}
	return out
}

type roomInput struct {
	Name       *string `json:"name"`
	ProjectID  *string `json:"projectId"`
	PlainCalls *string `json:"plainCalls"`
}

func (s *Server) applyRoomInput(r *http.Request, rm *domain.Room, in roomInput) error {
	if in.Name != nil {
		rm.Name = strings.TrimSpace(*in.Name)
	}
	if rm.Name == "" || utf8.RuneCountInString(rm.Name) > domain.RoomNameMax {
		return domain.Invalid("name", "give the room a name of up to 120 characters")
	}
	if in.ProjectID != nil {
		rm.ProjectID = strings.TrimSpace(*in.ProjectID)
		if rm.ProjectID == "none" {
			rm.ProjectID = ""
		}
		if rm.ProjectID != "" {
			if _, err := s.Store.Project(r.Context(), wsID(r), rm.ProjectID); err != nil {
				return domain.Invalid("projectId", "not a project of this workspace")
			}
		}
	}
	if in.PlainCalls != nil {
		rm.PlainCalls = *in.PlainCalls
	}
	if rm.PlainCalls == "" {
		rm.PlainCalls = domain.RoomPlainEveryone
	}
	if rm.PlainCalls != domain.RoomPlainEveryone && rm.PlainCalls != domain.RoomPlainNobody {
		return domain.Invalid("plainCalls", "use everyone or nobody")
	}
	return nil
}

func (s *Server) listRooms(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListRooms(r.Context(), wsID(r), r.URL.Query().Get("project"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if wf := r.URL.Query().Get("workflow"); wf != "" {
		list = slices.DeleteFunc(list, func(rm domain.Room) bool { return rm.WorkflowID != wf })
	}
	type item struct {
		domain.Room
		WorkflowName string   `json:"workflowName,omitempty"`
		Agents       []string `json:"agents"`
		Busy         bool     `json:"busy"`
	}
	out := make([]item, 0, len(list))
	for _, rm := range list {
		ps, _ := s.Store.RoomParticipants(r.Context(), rm.ID)
		names := make([]string, 0, len(ps))
		for _, p := range ps {
			names = append(names, p.Name)
		}
		it := item{Room: rm, Agents: names, Busy: s.Rooms != nil && s.Rooms.Busy(rm.ID)}
		if rm.WorkflowID != "" {
			if wf, err := s.Store.Workflow(r.Context(), rm.WorkspaceID, rm.WorkflowID); err == nil {
				it.WorkflowName = wf.Name
			}
		}
		out = append(out, it)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createRoom(w http.ResponseWriter, r *http.Request) {
	if s.Rooms == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "rooms are not available on this server")
		return
	}
	var in struct {
		roomInput
		// WorkflowID opens a workflow's own room: the existing one, or a
		// new one named after the workflow, in its project.
		WorkflowID   string             `json:"workflowId"`
		Participants []participantInput `json:"participants"`
	}
	if !decode(w, r, &in) {
		return
	}
	rm := domain.Room{WorkspaceID: wsID(r), CreatedBy: userFrom(r).ID}
	if in.WorkflowID != "" {
		wf, err := s.Store.Workflow(r.Context(), wsID(r), in.WorkflowID)
		if err != nil {
			s.fail(w, r, domain.Invalid("workflowId", "not a workflow of this workspace"))
			return
		}
		if cur, err := s.Store.WorkflowRoom(r.Context(), wsID(r), wf.ID); err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"room": cur})
			return
		}
		rm.WorkflowID, rm.ProjectID = wf.ID, wf.ProjectID
		if in.Name == nil {
			name := wf.Name
			if utf8.RuneCountInString(name) > domain.RoomNameMax {
				name = string([]rune(name)[:domain.RoomNameMax])
			}
			in.Name = &name
		}
		in.ProjectID = nil
	}
	if err := s.applyRoomInput(r, &rm, in.roomInput); err != nil {
		s.fail(w, r, err)
		return
	}
	if len(in.Participants) > domain.RoomAgentsMax {
		s.fail(w, r, domain.Invalid("participants", "a room has 8 agents at most"))
		return
	}
	var ps []domain.RoomParticipant
	for i, pin := range in.Participants {
		p := domain.RoomParticipant{Position: i}
		if err := s.applyParticipant(r, &p, pin, ps); err != nil {
			s.fail(w, r, err)
			return
		}
		ps = append(ps, p)
	}
	if err := s.Store.CreateRoom(r.Context(), &rm); err != nil {
		if rm.WorkflowID != "" {
			// Two people opened the workflow's room at once: one created it.
			if cur, gerr := s.Store.WorkflowRoom(r.Context(), wsID(r), rm.WorkflowID); gerr == nil {
				writeJSON(w, http.StatusOK, map[string]any{"room": cur})
				return
			}
		}
		s.fail(w, r, err)
		return
	}
	for i := range ps {
		ps[i].RoomID = rm.ID
		if err := s.Store.SaveRoomParticipant(r.Context(), rm.WorkspaceID, &ps[i]); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	names := make([]string, 0, len(ps))
	for _, p := range ps {
		names = append(names, p.Name)
	}
	s.auditRoom(r, "room.create", rm, map[string]any{"agents": names, "plainCalls": rm.PlainCalls, "workflowId": rm.WorkflowID})
	if ps == nil {
		ps = []domain.RoomParticipant{}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"room": rm, "participants": ps})
}

// roomProvider is what the panel shows before a provider first gets the
// room's content.
type roomProvider struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Remote bool   `json:"remote"` // a hosted API outside this server
	Found  bool   `json:"found"`
}

func (s *Server) getRoom(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	ps, err := s.Store.RoomParticipants(ctx, rm.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	tasks, err := s.Store.RoomTasks(ctx, rm.ID)
	if err == nil {
		tasks = s.Rooms.SettleTasks(ctx, rm, tasks)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	decisions, err := s.Store.RoomDecisions(ctx, rm.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	providers := []roomProvider{}
	if s.LLM != nil {
		list, _ := s.LLM.List(ctx, rm.WorkspaceID)
		for _, p := range ps {
			if slices.ContainsFunc(providers, func(x roomProvider) bool { return x.ID == p.ProviderID }) {
				continue
			}
			rp := roomProvider{ID: p.ProviderID}
			for _, info := range list {
				if info.ID == p.ProviderID {
					rp.Kind, rp.Name, rp.Found = info.Kind, info.Name, true
					rp.Remote = room.Remote(info.Kind)
				}
			}
			providers = append(providers, rp)
		}
	}
	pending := []map[string]any{}
	if s.Rooms.Tasks != nil {
		for _, t := range tasks {
			if t.State == domain.TaskRunning && t.ConversationID != "" {
				pending = append(pending, s.Rooms.Tasks.Pending(t.ConversationID)...)
			}
		}
		for _, c := range s.Rooms.Answering(rm.ID) {
			pending = append(pending, s.Rooms.Tasks.Pending(c)...)
		}
	}
	role, _ := r.Context().Value(ctxRole).(domain.Role)
	if ps == nil {
		ps = []domain.RoomParticipant{}
	}
	if tasks == nil {
		tasks = []domain.RoomTask{}
	}
	if decisions == nil {
		decisions = []domain.RoomMessage{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": rm, "participants": ps, "tasks": tasks, "decisions": decisions,
		"providers": providers, "busy": s.Rooms.Busy(rm.ID), "pending": pending,
		"canPost": role.Can(domain.ActEdit), "canManage": managesRoom(r, rm)})
}

func (s *Server) updateRoom(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok || !s.needRoomManager(w, r, rm) {
		return
	}
	var in roomInput
	if !decode(w, r, &in) {
		return
	}
	if err := s.applyRoomInput(r, &rm, in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Store.UpdateRoom(r.Context(), rm); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditRoom(r, "room.update", rm, map[string]any{"name": rm.Name, "projectId": rm.ProjectID, "plainCalls": rm.PlainCalls})
	s.Bus.Publish(room.Topic(rm.ID), "room.updated", rm)
	writeJSON(w, http.StatusOK, rm)
}

func (s *Server) deleteRoom(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok || !s.needRoomManager(w, r, rm) {
		return
	}
	s.Rooms.Stop(rm.ID)
	if tasks, err := s.Store.RoomTasks(r.Context(), rm.ID); err == nil && s.Rooms.Tasks != nil {
		for _, t := range tasks {
			if t.State == domain.TaskRunning && t.ConversationID != "" {
				s.Rooms.Tasks.Stop(t.ConversationID)
			}
		}
	}
	if err := s.Store.DeleteRoom(r.Context(), wsID(r), rm.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditRoom(r, "room.delete", rm, nil)
	s.Bus.Publish(room.Topic(rm.ID), "room.deleted", map[string]any{"id": rm.ID})
	w.WriteHeader(http.StatusNoContent)
}

type participantInput struct {
	Name        *string `json:"name"`
	ProviderID  *string `json:"providerId"`
	Model       *string `json:"model"`
	Instruction *string `json:"instruction"`
	Position    *int    `json:"position"`
}

// applyParticipant validates an agent's fields against the room's others.
func (s *Server) applyParticipant(r *http.Request, p *domain.RoomParticipant, in participantInput, others []domain.RoomParticipant) error {
	if in.Name != nil {
		p.Name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(*in.Name), "@"))
	}
	if err := domain.ValidRoomAgentName(p.Name); err != nil {
		return err
	}
	for _, o := range others {
		if o.ID != p.ID && strings.EqualFold(o.Name, p.Name) {
			return domain.Invalid("name", "another agent of this room has this name")
		}
	}
	if in.ProviderID != nil {
		p.ProviderID = strings.TrimSpace(*in.ProviderID)
	}
	if in.Model != nil {
		p.Model = strings.TrimSpace(*in.Model)
	}
	if in.Instruction != nil {
		p.Instruction = strings.TrimSpace(*in.Instruction)
	}
	if in.Position != nil {
		p.Position = *in.Position
	}
	if len(p.Model) > 200 {
		return domain.Invalid("model", "the model name is too long")
	}
	if utf8.RuneCountInString(p.Instruction) > domain.RoomInstructionMax {
		return domain.Invalid("instruction", "keep the instruction under 2,000 characters")
	}
	if p.ProviderID == "" {
		return domain.Invalid("providerId", "choose an AI provider")
	}
	if s.LLM != nil {
		list, err := s.LLM.List(r.Context(), wsID(r))
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(list, func(i llm.Info) bool { return i.ID == p.ProviderID }) {
			return domain.Invalid("providerId", "not an AI provider of this workspace")
		}
	}
	return nil
}

func (s *Server) addParticipant(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok || !s.needRoomManager(w, r, rm) {
		return
	}
	var in participantInput
	if !decode(w, r, &in) {
		return
	}
	others, err := s.Store.RoomParticipants(r.Context(), rm.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(others) >= domain.RoomAgentsMax {
		s.fail(w, r, domain.Invalid("participants", "a room has 8 agents at most"))
		return
	}
	p := domain.RoomParticipant{RoomID: rm.ID, Position: len(others)}
	if err := s.applyParticipant(r, &p, in, others); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Store.SaveRoomParticipant(r.Context(), rm.WorkspaceID, &p); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditRoom(r, "room.participant.add", rm, map[string]any{"agent": p.Name, "providerId": p.ProviderID, "model": p.Model})
	s.Bus.Publish(room.Topic(rm.ID), "room.participants", map[string]any{})
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) updateParticipant(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok || !s.needRoomManager(w, r, rm) {
		return
	}
	var in participantInput
	if !decode(w, r, &in) {
		return
	}
	others, err := s.Store.RoomParticipants(r.Context(), rm.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	i := slices.IndexFunc(others, func(p domain.RoomParticipant) bool { return p.ID == chi.URLParam(r, "pid") })
	if i < 0 {
		s.fail(w, r, domain.ErrNotFound)
		return
	}
	p := others[i]
	if err := s.applyParticipant(r, &p, in, others); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Store.SaveRoomParticipant(r.Context(), rm.WorkspaceID, &p); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditRoom(r, "room.participant.update", rm, map[string]any{"agent": p.Name, "providerId": p.ProviderID, "model": p.Model})
	s.Bus.Publish(room.Topic(rm.ID), "room.participants", map[string]any{})
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) deleteParticipant(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok || !s.needRoomManager(w, r, rm) {
		return
	}
	if s.Rooms.Busy(rm.ID) {
		s.fail(w, r, fmt.Errorf("%w: stop the agents first", domain.ErrConflict))
		return
	}
	p, err := s.participant(r, rm)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Store.DeleteRoomParticipant(r.Context(), rm.ID, p.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditRoom(r, "room.participant.remove", rm, map[string]any{"agent": p.Name})
	s.Bus.Publish(room.Topic(rm.ID), "room.participants", map[string]any{})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) participant(r *http.Request, rm domain.Room) (domain.RoomParticipant, error) {
	ps, err := s.Store.RoomParticipants(r.Context(), rm.ID)
	if err != nil {
		return domain.RoomParticipant{}, err
	}
	for _, p := range ps {
		if p.ID == chi.URLParam(r, "pid") {
			return p, nil
		}
	}
	return domain.RoomParticipant{}, domain.ErrNotFound
}

func (s *Server) listRoomMessages(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	msgs, err := s.Store.RoomMessages(r.Context(), rm.ID, before, limit+1)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	more := len(msgs) > limit
	if more {
		msgs = msgs[1:]
	}
	msgs = s.Rooms.Settle(r.Context(), msgs)
	if msgs == nil {
		msgs = []domain.RoomMessage{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs, "hasMore": more})
}

func (s *Server) postRoomMessage(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok {
		return
	}
	var in room.Post
	if !decode(w, r, &in) {
		return
	}
	before := len(rm.Acknowledged)
	out, err := s.Rooms.Send(r.Context(), userFrom(r), rm, s.roomPeople(r), in)
	if err != nil {
		s.roomFail(w, r, err)
		return
	}
	s.auditAcknowledged(r, rm, before)
	writeJSON(w, http.StatusAccepted, out)
}

// auditAcknowledged records providers confirmed for the room by a call.
func (s *Server) auditAcknowledged(r *http.Request, rm domain.Room, before int) {
	now, err := s.Store.Room(r.Context(), rm.WorkspaceID, rm.ID)
	if err == nil && len(now.Acknowledged) > before {
		s.auditRoom(r, "room.providers.acknowledge", rm, map[string]any{"providers": now.Acknowledged[before:]})
	}
}

func (s *Server) commentRound(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok {
		return
	}
	var in struct {
		Acknowledge bool `json:"acknowledge"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	before := len(rm.Acknowledged)
	answers, err := s.Rooms.Comment(r.Context(), userFrom(r), rm, in.Acknowledge)
	if err != nil {
		s.roomFail(w, r, err)
		return
	}
	s.auditAcknowledged(r, rm, before)
	writeJSON(w, http.StatusAccepted, map[string]any{"answers": answers})
}

func (s *Server) stopRoom(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stopped": s.Rooms.Stop(rm.ID)})
}

func (s *Server) retryRoomMessage(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok {
		return
	}
	var in struct {
		Acknowledge bool `json:"acknowledge"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	before := len(rm.Acknowledged)
	m, err := s.Rooms.Retry(r.Context(), userFrom(r), rm, chi.URLParam(r, "mid"), in.Acknowledge)
	if err != nil {
		s.roomFail(w, r, err)
		return
	}
	s.auditAcknowledged(r, rm, before)
	writeJSON(w, http.StatusAccepted, m)
}

func (s *Server) markDecision(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok {
		return
	}
	var in struct {
		Decision bool `json:"decision"`
	}
	if !decode(w, r, &in) {
		return
	}
	m, err := s.Store.RoomMessage(r.Context(), rm.ID, chi.URLParam(r, "mid"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if m.AuthorKind == domain.RoomAuthorAgent && m.State != domain.RoomAnswered {
		s.fail(w, r, domain.Invalid("message", "only a finished answer can be a decision"))
		return
	}
	m.Decision = in.Decision
	if err := s.Store.UpdateRoomMessage(r.Context(), m); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditRoom(r, "room.decision", rm, map[string]any{"message": m.ID, "decision": m.Decision})
	s.Bus.Publish(room.Topic(rm.ID), "room.message", m)
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) listRoomTasks(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok {
		return
	}
	tasks, err := s.Store.RoomTasks(r.Context(), rm.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if tasks == nil {
		tasks = []domain.RoomTask{}
	}
	writeJSON(w, http.StatusOK, tasks)
}

func (s *Server) createRoomTask(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok {
		return
	}
	var in room.NewTask
	if !decode(w, r, &in) {
		return
	}
	t, err := s.Rooms.CreateTask(r.Context(), s.Store, userFrom(r), rm, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditRoom(r, "room.task.assign", rm, map[string]any{"task": t.ID, "assignee": t.AssigneeID, "workflowId": t.WorkflowID})
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) approveRoomTask(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok || !s.needRoomManager(w, r, rm) {
		return
	}
	t, err := s.Rooms.Approve(r.Context(), userFrom(r), rm, chi.URLParam(r, "tid"))
	if err != nil {
		s.roomFail(w, r, err)
		return
	}
	s.auditRoom(r, "room.task.approve", rm, map[string]any{"task": t.ID, "assignee": t.AssigneeID, "workflowId": t.WorkflowID})
	if t.State == domain.TaskRunning {
		s.auditRoom(r, "room.task.run", rm, map[string]any{"task": t.ID, "workflowId": t.WorkflowID, "conversationId": t.ConversationID})
	}
	writeJSON(w, http.StatusOK, t)
}

// roomEvents streams a room's events: messages, answers as they are
// written, rounds, tasks and the approvals of running tasks.
func (s *Server) roomEvents(w http.ResponseWriter, r *http.Request) {
	rm, ok := s.loadRoom(w, r)
	if !ok {
		return
	}
	s.stream(w, r, room.Topic(rm.ID), nil)
}
