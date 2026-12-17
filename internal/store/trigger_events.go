package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/uptrace/bun"
)

// triggerEventRow remembers an event a module trigger started a run for, so
// the same event sent again (services retry deliveries) starts nothing. Only
// a hash of the event's id is kept, never the event itself.
type triggerEventRow struct {
	bun.BaseModel `bun:"table:trigger_events"`
	WorkflowID    string    `bun:",pk,type:varchar(64)"`
	EventKey      string    `bun:",pk,type:varchar(64)"` // sha256 of the trigger type and the event id, hex
	SeenAt        time.Time `bun:",notnull"`
}

// TriggerEventTTL is how long an event is remembered: longer than services
// keep retrying a delivery.
const TriggerEventTTL = 8 * 24 * time.Hour

// ClaimTriggerEvent records an event of a workflow's trigger and reports
// whether it is new. Two deliveries of the same event racing each other
// both try to insert the same key, and only one succeeds.
func (s *Store) ClaimTriggerEvent(ctx context.Context, workflowID, triggerType, eventID string) (bool, error) {
	r := triggerEventRow{WorkflowID: workflowID, EventKey: eventKey(triggerType, eventID), SeenAt: now()}
	if _, err := s.db.NewInsert().Model(&r).Exec(ctx); err != nil {
		if isUnique(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// PruneTriggerEvents forgets events older than TriggerEventTTL.
func (s *Store) PruneTriggerEvents(ctx context.Context) (int64, error) {
	res, err := s.db.NewDelete().Model((*triggerEventRow)(nil)).Where("seen_at < ?", now().Add(-TriggerEventTTL)).Exec(ctx)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ForgetTriggerEvent drops a claimed event whose run could not be queued,
// so the service's next try starts it.
func (s *Store) ForgetTriggerEvent(ctx context.Context, workflowID, triggerType, eventID string) error {
	_, err := s.db.NewDelete().Model((*triggerEventRow)(nil)).Where("workflow_id = ?", workflowID).
		Where("event_key = ?", eventKey(triggerType, eventID)).Exec(ctx)
	return err
}

func eventKey(triggerType, eventID string) string {
	sum := sha256.Sum256([]byte(triggerType + "\x00" + eventID))
	return hex.EncodeToString(sum[:])
}
