package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

// ConversationForWorkflow returns the workflow's conversation, creating it.
func (s *Store) ConversationForWorkflow(ctx context.Context, wf domain.Workflow, userID string) (domain.Conversation, error) {
	var r conversationRow
	// A room task's conversation is about the workflow too, but it is the
	// room's: the editor keeps showing the workflow's own conversation.
	err := s.rd.NewSelect().Model(&r).Where("workflow_id = ?", wf.ID).
		WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.Where("room_id IS NULL").WhereOr("room_id = ''")
		}).Order("created_at DESC").Limit(1).Scan(ctx)
	if err == nil {
		return domain.Conversation{ID: r.ID, WorkspaceID: r.WorkspaceID, WorkflowID: r.WorkflowID, Title: r.Title,
			CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt}, nil
	}
	if notFound(err) != domain.ErrNotFound {
		return domain.Conversation{}, err
	}
	c := domain.Conversation{ID: domain.NewID(), WorkspaceID: wf.WorkspaceID, WorkflowID: wf.ID, Title: wf.Name,
		CreatedBy: userID, CreatedAt: now()}
	_, err = s.db.NewInsert().Model(&conversationRow{ID: c.ID, WorkspaceID: c.WorkspaceID, WorkflowID: c.WorkflowID,
		Title: c.Title, CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt}).Exec(ctx)
	return c, err
}

// ConversationForWorkspace returns (creating it on first use) a person's
// conversation with the workspace assistant: the one opened from any screen
// but a workflow's editor, so it belongs to no workflow.
func (s *Store) ConversationForWorkspace(ctx context.Context, workspaceID, userID string) (domain.Conversation, error) {
	var r conversationRow
	err := s.rd.NewSelect().Model(&r).Where("workspace_id = ?", workspaceID).Where("workflow_id = ''").
		Where("created_by = ?", userID).
		WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.Where("room_id IS NULL").WhereOr("room_id = ''")
		}).Order("created_at DESC").Limit(1).Scan(ctx)
	if err == nil {
		return domain.Conversation{ID: r.ID, WorkspaceID: r.WorkspaceID, Title: r.Title,
			CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt}, nil
	}
	if notFound(err) != domain.ErrNotFound {
		return domain.Conversation{}, err
	}
	c := domain.Conversation{ID: domain.NewID(), WorkspaceID: workspaceID, Title: "Assistant", CreatedBy: userID, CreatedAt: now()}
	_, err = s.db.NewInsert().Model(&conversationRow{ID: c.ID, WorkspaceID: c.WorkspaceID, Title: c.Title,
		CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt}).Exec(ctx)
	return c, err
}

// CreateRoomConversation starts the assistant conversation a room task
// runs in: about the task's workflow, but apart from its own conversation.
func (s *Store) CreateRoomConversation(ctx context.Context, wf domain.Workflow, roomID, title, userID string) (domain.Conversation, error) {
	c := domain.Conversation{ID: domain.NewID(), WorkspaceID: wf.WorkspaceID, WorkflowID: wf.ID, Title: title,
		CreatedBy: userID, CreatedAt: now()}
	_, err := s.db.NewInsert().Model(&conversationRow{ID: c.ID, WorkspaceID: c.WorkspaceID, WorkflowID: c.WorkflowID,
		Title: c.Title, CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt, RoomID: roomID}).Exec(ctx)
	return c, err
}

// AddMessage appends a message to a conversation.
func (s *Store) AddMessage(ctx context.Context, m *domain.Message) error {
	if m.ID == "" {
		m.ID = domain.NewID()
	}
	m.CreatedAt = now()
	var parts []any
	if len(m.Parts) > 0 {
		if err := json.Unmarshal(m.Parts, &parts); err != nil {
			return err
		}
	}
	_, err := s.db.NewInsert().Model(&messageRow{ID: m.ID, ConversationID: m.ConversationID, Role: m.Role, Parts: parts,
		Provider: m.Provider, Model: m.Model, InputTokens: m.InputTokens, OutputTokens: m.OutputTokens, CreatedAt: m.CreatedAt}).Exec(ctx)
	return err
}

// Messages lists messages of a conversation in order.
func (s *Store) Messages(ctx context.Context, conversationID string) ([]domain.Message, error) {
	var rows []messageRow
	if err := s.rd.NewSelect().Model(&rows).Where("conversation_id = ?", conversationID).Order("created_at ASC", "id ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.Message, len(rows))
	for i, r := range rows {
		b, _ := json.Marshal(r.Parts)
		out[i] = domain.Message{ID: r.ID, ConversationID: r.ConversationID, Role: r.Role, Parts: b,
			Provider: r.Provider, Model: r.Model, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, CreatedAt: r.CreatedAt}
	}
	return out, nil
}

// ClearConversation deletes all messages of a conversation.
func (s *Store) ClearConversation(ctx context.Context, conversationID string) error {
	if _, err := s.db.NewDelete().Model((*messageRow)(nil)).Where("conversation_id = ?", conversationID).Exec(ctx); err != nil {
		return err
	}
	return deleteAgentTurns(ctx, s.db, conversationID)
}

// TruncateConversation deletes a message of a conversation and every
// message after it (an edited message replaces what followed it).
// ErrNotFound when the message is not in the conversation.
func (s *Store) TruncateConversation(ctx context.Context, conversationID, fromMessageID string) error {
	msgs, err := s.Messages(ctx, conversationID)
	if err != nil {
		return err
	}
	var ids []string
	for i, m := range msgs {
		if m.ID == fromMessageID {
			for _, x := range msgs[i:] {
				ids = append(ids, x.ID)
			}
			break
		}
	}
	if len(ids) == 0 {
		return domain.ErrNotFound
	}
	_, err = s.db.NewDelete().Model((*messageRow)(nil)).Where("conversation_id = ?", conversationID).
		Where("id IN (?)", bun.In(ids)).Exec(ctx)
	return err
}

type conversationRow struct {
	bun.BaseModel `bun:"table:conversations"`
	ID            string    `bun:",pk,type:varchar(64)"`
	WorkspaceID   string    `bun:",notnull,type:varchar(64)"`
	WorkflowID    string    `bun:",notnull,type:varchar(64)"`
	Title         string    `bun:",notnull,type:varchar(300)"`
	CreatedBy     string    `bun:",notnull,type:varchar(64)"`
	CreatedAt     time.Time `bun:",notnull"`
	// RoomID is set on the conversation a room task runs in; empty on a
	// workflow's own conversation.
	RoomID string `bun:",nullzero,type:varchar(64)"`
}

type messageRow struct {
	bun.BaseModel  `bun:"table:messages"`
	ID             string    `bun:",pk,type:varchar(64)"`
	ConversationID string    `bun:",notnull,type:varchar(64)"`
	Role           string    `bun:",notnull,type:varchar(16)"`
	Parts          []any     `bun:",type:json"`
	Provider       string    `bun:",notnull,type:varchar(64),default:''"`
	Model          string    `bun:",notnull,type:varchar(200),default:''"`
	InputTokens    int       `bun:",notnull,default:0"`
	OutputTokens   int       `bun:",notnull,default:0"`
	CreatedAt      time.Time `bun:",notnull"`
}
