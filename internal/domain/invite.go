package domain

import "time"

// Invite lets one person create their own account, with a workspace of their
// own, from a link an instance administrator hands them (no e-mail is sent).
// The link works once and until it expires; only its hash is stored.
type Invite struct {
	ID        string     `json:"id"`
	Label     string     `json:"label"` // who it is for, as the administrator wrote it
	CreatedBy string     `json:"createdBy,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt time.Time  `json:"expiresAt"`
	UsedAt    *time.Time `json:"usedAt,omitempty"`
	UsedBy    string     `json:"usedBy,omitempty"` // the e-mail of the account it created
}

// Open reports whether the invite can still be used.
func (i Invite) Open(now time.Time) bool { return i.UsedAt == nil && now.Before(i.ExpiresAt) }
