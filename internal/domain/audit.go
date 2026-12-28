package domain

import "time"

// Actors of audit events.
const (
	ActorUser     = "user"     // a person, through the UI or an API key
	ActorAgent    = "agent"    // the AI assistant acting for a person
	ActorWorkflow = "workflow" // a running workflow (e.g. an infrastructure change)
	ActorSystem   = "system"   // capivaraflow itself (migrations, retention, scheduler)
)

// AuditEvent records who did what, where. ProjectID is filled from the
// workflow when only WorkflowID is known.
type AuditEvent struct {
	ID          string         `json:"id"`
	WorkspaceID string         `json:"workspaceId"`
	ProjectID   string         `json:"projectId,omitempty"`
	WorkflowID  string         `json:"workflowId,omitempty"`
	ExecutionID string         `json:"executionId,omitempty"`
	UserID      string         `json:"userId,omitempty"`
	UserName    string         `json:"userName,omitempty"`
	Actor       string         `json:"actor"`
	Action      string         `json:"action"`
	Target      string         `json:"target,omitempty"`
	TargetName  string         `json:"targetName,omitempty"`
	IP          string         `json:"ip,omitempty"`
	Via         string         `json:"via,omitempty"` // ui | api-key | mcp
	Details     map[string]any `json:"details,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
}

// AuditQuery filters audit events. Zero values mean "any".
type AuditQuery struct {
	WorkspaceID  string
	ProjectID    string
	WorkflowID   string
	Actor        string
	ActionPrefix string // e.g. "workflow." or "infra."; several with commas
	Before       time.Time
	Limit        int
}

// LogLine is one message a node wrote while running.
type LogLine struct {
	Time    time.Time `json:"time"`
	Message string    `json:"message"`
}
