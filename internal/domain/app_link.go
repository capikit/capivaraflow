package domain

import "time"

// AppLink is a personal link to a restricted app: whoever opens it sees
// that app and nothing else, without an account. Each person gets their
// own, so one can be taken back without touching the others. Only the hash
// of its key is stored; the link is shown once, when it is made.
type AppLink struct {
	ID         string     `json:"id"`
	AppID      string     `json:"appId"`
	Label      string     `json:"label"` // who it is for, as the author wrote it
	CreatedBy  string     `json:"createdBy,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}
