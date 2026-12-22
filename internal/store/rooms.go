package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type roomRow struct {
	bun.BaseModel `bun:"table:rooms"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	ProjectID     string    `bun:",notnull,type:varchar(64),default:''"`
	WorkflowID    string    `bun:",nullzero,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(200)"`
	CreatedBy     string    `bun:",notnull,type:varchar(64)"`
	PlainCalls    string    `bun:",notnull,type:varchar(16),default:'everyone'"`
	Acknowledged  []string  `bun:",type:json"`
	CreatedAt     time.Time `bun:",notnull"`
	UpdatedAt     time.Time `bun:",notnull"`
}

type roomParticipantRow struct {
	bun.BaseModel `bun:"table:room_participants"`
	ID            string    `bun:",pk,type:varchar(64)"`
	RoomID        string    `bun:",notnull,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Name          string    `bun:",notnull,type:varchar(64)"`
	ProviderID    string    `bun:",notnull,type:varchar(64)"`
	Model         string    `bun:",notnull,type:varchar(200),default:''"`
	Instruction   string    `bun:",notnull,type:text"`
	Position      int       `bun:",notnull,default:0"`
	CreatedAt     time.Time `bun:",notnull"`
}

type roomMessageRow struct {
	bun.BaseModel `bun:"table:room_messages"`
	ID            string    `bun:",pk,type:varchar(64)"`
	RoomID        string    `bun:",notnull,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	Seq           int64     `bun:",notnull"`
	AuthorKind    string    `bun:",notnull,type:varchar(16)"`
	AuthorID      string    `bun:",notnull,type:varchar(64)"`
	AuthorName    string    `bun:",notnull,type:varchar(200)"`
	Provider      string    `bun:",notnull,type:varchar(64),default:''"`
	Model         string    `bun:",notnull,type:varchar(200),default:''"`
	Text          string    `bun:",notnull,type:text"`
	ReplyTo       string    `bun:",notnull,type:varchar(64),default:''"`
	RoundID       string    `bun:",notnull,type:varchar(64),default:''"`
	Kind          string    `bun:",notnull,type:varchar(16),default:'message'"`
	State         string    `bun:",notnull,type:varchar(16),default:''"`
	Error         string    `bun:",notnull,type:text"`
	Decision      bool      `bun:",notnull,default:false"`
	Mentions      []string  `bun:",type:json"`
	TaskID        string    `bun:",notnull,type:varchar(64),default:''"`
	InputTokens   int       `bun:",notnull,default:0"`
	OutputTokens  int       `bun:",notnull,default:0"`
	CreatedAt     time.Time `bun:",notnull"`
}

type roomTaskRow struct {
	bun.BaseModel   `bun:"table:room_tasks"`
	ID              string    `bun:",pk,type:varchar(64)"`
	RoomID          string    `bun:",notnull,type:varchar(64)"`
	WorkspaceID     string    `bun:",notnull,type:varchar(64)"`
	MessageID       string    `bun:",notnull,type:varchar(64),default:''"`
	AssigneeID      string    `bun:",notnull,type:varchar(64)"`
	Scope           string    `bun:",notnull,type:text"`
	WorkflowID      string    `bun:",notnull,type:varchar(64),default:''"`
	State           string    `bun:",notnull,type:varchar(16)"`
	CreatedBy       string    `bun:",notnull,type:varchar(64)"`
	ApprovedBy      string    `bun:",notnull,type:varchar(64),default:''"`
	ConversationID  string    `bun:",notnull,type:varchar(64),default:''"`
	ResultMessageID string    `bun:",notnull,type:varchar(64),default:''"`
	Error           string    `bun:",notnull,type:text"`
	CreatedAt       time.Time `bun:",notnull"`
	UpdatedAt       time.Time `bun:",notnull"`
}

func (r roomRow) domain() domain.Room {
	ack := r.Acknowledged
	if ack == nil {
		ack = []string{}
	}
	return domain.Room{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, WorkflowID: r.WorkflowID, Name: r.Name,
		CreatedBy: r.CreatedBy, PlainCalls: r.PlainCalls, Acknowledged: ack, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func (r roomParticipantRow) domain() domain.RoomParticipant {
	return domain.RoomParticipant{ID: r.ID, RoomID: r.RoomID, Name: r.Name, ProviderID: r.ProviderID, Model: r.Model,
		Instruction: r.Instruction, Position: r.Position, CreatedAt: r.CreatedAt}
}

func (r roomMessageRow) domain() domain.RoomMessage {
	return domain.RoomMessage{ID: r.ID, RoomID: r.RoomID, Seq: r.Seq, AuthorKind: r.AuthorKind, AuthorID: r.AuthorID,
		AuthorName: r.AuthorName, Provider: r.Provider, Model: r.Model, Text: r.Text, ReplyTo: r.ReplyTo, RoundID: r.RoundID,
		Kind: r.Kind, State: r.State, Error: r.Error, Decision: r.Decision, Mentions: r.Mentions, TaskID: r.TaskID,
		InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, CreatedAt: r.CreatedAt}
}

func (r roomTaskRow) domain() domain.RoomTask {
	return domain.RoomTask{ID: r.ID, RoomID: r.RoomID, MessageID: r.MessageID, AssigneeID: r.AssigneeID, Scope: r.Scope,
		WorkflowID: r.WorkflowID, State: r.State, CreatedBy: r.CreatedBy, ApprovedBy: r.ApprovedBy,
		ConversationID: r.ConversationID, ResultMessageID: r.ResultMessageID, Error: r.Error,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

// CreateRoom stores a new room.
func (s *Store) CreateRoom(ctx context.Context, r *domain.Room) error {
	if r.ID == "" {
		r.ID = domain.NewID()
	}
	r.CreatedAt = now()
	r.UpdatedAt = r.CreatedAt
	if r.Acknowledged == nil {
		r.Acknowledged = []string{}
	}
	_, err := s.db.NewInsert().Model(&roomRow{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, WorkflowID: r.WorkflowID, Name: r.Name,
		CreatedBy: r.CreatedBy, PlainCalls: r.PlainCalls, Acknowledged: r.Acknowledged, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}).Exec(ctx)
	return err
}

// Room loads a room of a workspace.
func (s *Store) Room(ctx context.Context, workspaceID, id string) (domain.Room, error) {
	var r roomRow
	if err := s.rd.NewSelect().Model(&r).Where("workspace_id = ?", workspaceID).Where("id = ?", id).Scan(ctx); err != nil {
		return domain.Room{}, notFound(err)
	}
	return r.domain(), nil
}

// WorkflowRoom loads the room of a workflow (ErrNotFound when it has none).
func (s *Store) WorkflowRoom(ctx context.Context, workspaceID, workflowID string) (domain.Room, error) {
	var r roomRow
	if err := s.rd.NewSelect().Model(&r).Where("workspace_id = ?", workspaceID).Where("workflow_id = ?", workflowID).Scan(ctx); err != nil {
		return domain.Room{}, notFound(err)
	}
	return r.domain(), nil
}

// ListRooms lists a workspace's rooms, newest change first; projectID
// filters ("none": rooms in no project; empty: all).
func (s *Store) ListRooms(ctx context.Context, workspaceID, projectID string) ([]domain.Room, error) {
	var rows []roomRow
	q := s.rd.NewSelect().Model(&rows).Where("workspace_id = ?", workspaceID)
	switch projectID {
	case "":
	case "none":
		q = q.Where("project_id = ''")
	default:
		q = q.Where("project_id = ?", projectID)
	}
	if err := q.Order("updated_at DESC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Room, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, nil
}

// UpdateRoom saves a room's name, project, setting and acknowledged providers.
func (s *Store) UpdateRoom(ctx context.Context, r domain.Room) error {
	if r.Acknowledged == nil {
		r.Acknowledged = []string{}
	}
	row := roomRow{ID: r.ID, Name: r.Name, ProjectID: r.ProjectID, PlainCalls: r.PlainCalls, Acknowledged: r.Acknowledged, UpdatedAt: now()}
	res, err := s.db.NewUpdate().Model(&row).Column("name", "project_id", "plain_calls", "acknowledged", "updated_at").
		WherePK().Where("workspace_id = ?", r.WorkspaceID).Exec(ctx)
	return affected(res, err)
}

// TouchRoom marks a room as changed now (a new message), for the list order.
func (s *Store) TouchRoom(ctx context.Context, roomID string) error {
	_, err := s.db.NewUpdate().Model((*roomRow)(nil)).Set("updated_at = ?", now()).Where("id = ?", roomID).Exec(ctx)
	return err
}

// DeleteRoom deletes a room with its participants, messages and tasks.
func (s *Store) DeleteRoom(ctx context.Context, workspaceID, id string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewDelete().Model((*roomRow)(nil)).Where("workspace_id = ?", workspaceID).Where("id = ?", id).Exec(ctx)
		if err := affected(res, err); err != nil {
			return err
		}
		for _, m := range []any{(*roomParticipantRow)(nil), (*roomMessageRow)(nil), (*roomTaskRow)(nil)} {
			if _, err := tx.NewDelete().Model(m).Where("room_id = ?", id).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

// RoomParticipants lists a room's agents in their order.
func (s *Store) RoomParticipants(ctx context.Context, roomID string) ([]domain.RoomParticipant, error) {
	var rows []roomParticipantRow
	if err := s.rd.NewSelect().Model(&rows).Where("room_id = ?", roomID).Order("position ASC", "created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.RoomParticipant, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, nil
}

// SaveRoomParticipant adds an agent (no id) or changes one of the room.
func (s *Store) SaveRoomParticipant(ctx context.Context, workspaceID string, p *domain.RoomParticipant) error {
	row := roomParticipantRow{ID: p.ID, RoomID: p.RoomID, WorkspaceID: workspaceID, Name: p.Name, ProviderID: p.ProviderID,
		Model: p.Model, Instruction: p.Instruction, Position: p.Position, CreatedAt: p.CreatedAt}
	if p.ID == "" {
		p.ID = domain.NewID()
		p.CreatedAt = now()
		row.ID, row.CreatedAt = p.ID, p.CreatedAt
		_, err := s.db.NewInsert().Model(&row).Exec(ctx)
		return err
	}
	res, err := s.db.NewUpdate().Model((*roomParticipantRow)(nil)).
		Set("name = ?", p.Name).Set("provider_id = ?", p.ProviderID).Set("model = ?", p.Model).
		Set("instruction = ?", p.Instruction).Set("position = ?", p.Position).
		Where("room_id = ?", p.RoomID).Where("id = ?", p.ID).Exec(ctx)
	return affected(res, err)
}

// DeleteRoomParticipant removes an agent; its messages stay with its name.
func (s *Store) DeleteRoomParticipant(ctx context.Context, roomID, id string) error {
	res, err := s.db.NewDelete().Model((*roomParticipantRow)(nil)).Where("room_id = ?", roomID).Where("id = ?", id).Exec(ctx)
	return affected(res, err)
}

// AddRoomMessage appends a message, numbering it after the room's last
// one. Callers serialise additions to one room (room.Service does).
func (s *Store) AddRoomMessage(ctx context.Context, workspaceID string, m *domain.RoomMessage) error {
	if m.ID == "" {
		m.ID = domain.NewID()
	}
	if m.Kind == "" {
		m.Kind = domain.RoomKindMessage
	}
	m.CreatedAt = now()
	var last struct {
		Seq int64 `bun:"seq"`
	}
	err := s.rd.NewSelect().Model((*roomMessageRow)(nil)).ColumnExpr("COALESCE(MAX(seq), 0) AS seq").
		Where("room_id = ?", m.RoomID).Scan(ctx, &last)
	if err != nil {
		return err
	}
	m.Seq = last.Seq + 1
	_, err = s.db.NewInsert().Model(messageRowOf(workspaceID, *m)).Exec(ctx)
	return err
}

func messageRowOf(workspaceID string, m domain.RoomMessage) *roomMessageRow {
	mentions := m.Mentions
	if mentions == nil {
		mentions = []string{}
	}
	return &roomMessageRow{ID: m.ID, RoomID: m.RoomID, WorkspaceID: workspaceID, Seq: m.Seq, AuthorKind: m.AuthorKind,
		AuthorID: m.AuthorID, AuthorName: m.AuthorName, Provider: m.Provider, Model: m.Model, Text: m.Text, ReplyTo: m.ReplyTo,
		RoundID: m.RoundID, Kind: m.Kind, State: m.State, Error: m.Error, Decision: m.Decision, Mentions: mentions,
		TaskID: m.TaskID, InputTokens: m.InputTokens, OutputTokens: m.OutputTokens, CreatedAt: m.CreatedAt}
}

// UpdateRoomMessage saves what changes on a message after it is written:
// an agent's text, state, model and tokens, and the decision mark.
func (s *Store) UpdateRoomMessage(ctx context.Context, m domain.RoomMessage) error {
	res, err := s.db.NewUpdate().Model((*roomMessageRow)(nil)).
		Set("text = ?", m.Text).Set("state = ?", m.State).Set("error = ?", m.Error).Set("decision = ?", m.Decision).
		Set("provider = ?", m.Provider).Set("model = ?", m.Model).
		Set("input_tokens = ?", m.InputTokens).Set("output_tokens = ?", m.OutputTokens).
		Where("room_id = ?", m.RoomID).Where("id = ?", m.ID).Exec(ctx)
	return affected(res, err)
}

// RoomMessage loads one message of a room.
func (s *Store) RoomMessage(ctx context.Context, roomID, id string) (domain.RoomMessage, error) {
	var r roomMessageRow
	if err := s.rd.NewSelect().Model(&r).Where("room_id = ?", roomID).Where("id = ?", id).Scan(ctx); err != nil {
		return domain.RoomMessage{}, notFound(err)
	}
	return r.domain(), nil
}

// RoomMessages lists a room's messages in order: the last limit before seq
// before (0: the newest), or every message when limit is 0.
func (s *Store) RoomMessages(ctx context.Context, roomID string, before int64, limit int) ([]domain.RoomMessage, error) {
	var rows []roomMessageRow
	q := s.rd.NewSelect().Model(&rows).Where("room_id = ?", roomID)
	if before > 0 {
		q = q.Where("seq < ?", before)
	}
	if limit > 0 {
		q = q.Order("seq DESC").Limit(int64(limit))
	} else {
		q = q.Order("seq ASC")
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.RoomMessage, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	if limit > 0 { // newest first from the query; give them in order
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, nil
}

// RoomDecisions lists the messages marked as decisions, in order.
func (s *Store) RoomDecisions(ctx context.Context, roomID string) ([]domain.RoomMessage, error) {
	var rows []roomMessageRow
	if err := s.rd.NewSelect().Model(&rows).Where("room_id = ?", roomID).Where("decision = ?", true).Order("seq ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.RoomMessage, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, nil
}

// CreateRoomTask stores a new task.
func (s *Store) CreateRoomTask(ctx context.Context, workspaceID string, t *domain.RoomTask) error {
	if t.ID == "" {
		t.ID = domain.NewID()
	}
	t.CreatedAt = now()
	t.UpdatedAt = t.CreatedAt
	_, err := s.db.NewInsert().Model(&roomTaskRow{ID: t.ID, RoomID: t.RoomID, WorkspaceID: workspaceID, MessageID: t.MessageID,
		AssigneeID: t.AssigneeID, Scope: t.Scope, WorkflowID: t.WorkflowID, State: t.State, CreatedBy: t.CreatedBy,
		ApprovedBy: t.ApprovedBy, ConversationID: t.ConversationID, ResultMessageID: t.ResultMessageID, Error: t.Error,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}).Exec(ctx)
	return err
}

// UpdateRoomTask saves a task's state, approval, conversation and result.
func (s *Store) UpdateRoomTask(ctx context.Context, t domain.RoomTask) error {
	res, err := s.db.NewUpdate().Model((*roomTaskRow)(nil)).
		Set("state = ?", t.State).Set("approved_by = ?", t.ApprovedBy).Set("conversation_id = ?", t.ConversationID).
		Set("result_message_id = ?", t.ResultMessageID).Set("error = ?", t.Error).Set("updated_at = ?", now()).
		Where("room_id = ?", t.RoomID).Where("id = ?", t.ID).Exec(ctx)
	return affected(res, err)
}

// RoomTask loads one task of a room.
func (s *Store) RoomTask(ctx context.Context, roomID, id string) (domain.RoomTask, error) {
	var r roomTaskRow
	if err := s.rd.NewSelect().Model(&r).Where("room_id = ?", roomID).Where("id = ?", id).Scan(ctx); err != nil {
		return domain.RoomTask{}, notFound(err)
	}
	return r.domain(), nil
}

// RoomTasks lists a room's tasks, oldest first.
func (s *Store) RoomTasks(ctx context.Context, roomID string) ([]domain.RoomTask, error) {
	var rows []roomTaskRow
	if err := s.rd.NewSelect().Model(&rows).Where("room_id = ?", roomID).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.RoomTask, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, nil
}

// affected turns an update or delete that matched no row into ErrNotFound.
func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}
