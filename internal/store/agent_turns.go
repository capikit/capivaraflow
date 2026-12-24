package store

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"capivaraflow/internal/domain"
)

type agentTurnRow struct {
	bun.BaseModel  `bun:"table:agent_turns"`
	ID             string     `bun:",pk,type:varchar(64)"`
	WorkspaceID    string     `bun:",notnull,type:varchar(64)"`
	ConversationID string     `bun:",notnull,type:varchar(64)"`
	UserID         string     `bun:",notnull,type:varchar(64),default:''"`
	Status         string     `bun:",notnull,type:varchar(16)"`
	Error          string     `bun:",notnull,type:text,default:('')"`
	Reason         string     `bun:",notnull,type:varchar(32),default:''"`
	StartedAt      time.Time  `bun:",notnull"`
	EndedAt        *time.Time `bun:",nullzero"`
}

func (r agentTurnRow) domain() domain.AgentTurn {
	return domain.AgentTurn{ID: r.ID, WorkspaceID: r.WorkspaceID, ConversationID: r.ConversationID, UserID: r.UserID,
		Status: domain.TurnStatus(r.Status), Error: r.Error, Reason: r.Reason, StartedAt: r.StartedAt, EndedAt: r.EndedAt}
}

// maxTurnError keeps a stored reason readable: providers sometimes answer
// with whole pages.
const maxTurnError = 2000

// keptTurns is how many turns a conversation remembers.
const keptTurns = 50

// StartAgentTurn records that the assistant began working on a message.
func (s *Store) StartAgentTurn(ctx context.Context, t *domain.AgentTurn) error {
	if t.ID == "" {
		t.ID = domain.NewID()
	}
	t.Status, t.StartedAt = domain.TurnRunning, now()
	_, err := s.db.NewInsert().Model(&agentTurnRow{ID: t.ID, WorkspaceID: t.WorkspaceID, ConversationID: t.ConversationID,
		UserID: t.UserID, Status: string(t.Status), StartedAt: t.StartedAt}).Exec(ctx)
	if err != nil {
		return err
	}
	// Old turns of the conversation go: the last ones are what explains it.
	old := s.db.NewSelect().Model((*agentTurnRow)(nil)).Column("id").Where("conversation_id = ?", t.ConversationID).
		Order("started_at DESC").Offset(keptTurns).Limit(1000)
	_, err = s.db.NewDelete().Model((*agentTurnRow)(nil)).Where("id IN (SELECT id FROM (?) AS old)", old).Exec(ctx)
	return err
}

// EndAgentTurn records how a turn ended and, when it did not end well, why.
func (s *Store) EndAgentTurn(ctx context.Context, id string, status domain.TurnStatus, errText, reason string) error {
	end := now()
	_, err := s.db.NewUpdate().Model((*agentTurnRow)(nil)).Set("status = ?", string(status)).
		Set("error = ?", cut(errText, maxTurnError)).Set("reason = ?", cut(reason, 32)).Set("ended_at = ?", end).
		Where("id = ?", id).Exec(ctx)
	return err
}

// AgentTurns lists a conversation's last turns, newest first.
func (s *Store) AgentTurns(ctx context.Context, conversationID string, limit int) ([]domain.AgentTurn, error) {
	if limit <= 0 || limit > keptTurns {
		limit = keptTurns
	}
	var rows []agentTurnRow
	if err := s.rd.NewSelect().Model(&rows).Where("conversation_id = ?", conversationID).
		Order("started_at DESC").Limit(int64(limit)).Scan(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.AgentTurn, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, nil
}

// InterruptAgentTurns closes the turns a previous process left running:
// nothing is working on them any more. It returns how many there were.
func (s *Store) InterruptAgentTurns(ctx context.Context) (int, error) {
	res, err := s.db.NewUpdate().Model((*agentTurnRow)(nil)).Set("status = ?", string(domain.TurnInterrupted)).
		Set("error = ?", domain.TurnInterruptedText).Set("ended_at = ?", now()).
		Where("status = ?", string(domain.TurnRunning)).Exec(ctx)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// deleteAgentTurns forgets the turns of conversations that are deleted.
func deleteAgentTurns(ctx context.Context, db bun.IDB, conversationIDs ...string) error {
	if len(conversationIDs) == 0 {
		return nil
	}
	_, err := db.NewDelete().Model((*agentTurnRow)(nil)).Where("conversation_id IN (?)", bun.In(conversationIDs)).Exec(ctx)
	return err
}
