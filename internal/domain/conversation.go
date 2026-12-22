package domain

import (
	"encoding/json"
	"time"
)

// AgentMode controls how much autonomy the agent has in a conversation.
type AgentMode string

const (
	AgentPlan AgentMode = "plan" // talk and propose only
	AgentAsk  AgentMode = "ask"  // every change needs approval
	AgentAuto AgentMode = "auto" // edits the draft freely
)

// Valid reports whether m is known.
func (m AgentMode) Valid() bool { return m == AgentPlan || m == AgentAsk || m == AgentAuto }

// Conversation is a chat between a user and the agent about one workflow.
type Conversation struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	WorkflowID  string    `json:"workflowId"`
	Title       string    `json:"title"`
	CreatedBy   string    `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Message is one turn of a conversation. Parts mirror llm.Part and are kept
// as JSON so they can be replayed to the provider unchanged.
type Message struct {
	ID             string          `json:"id"`
	ConversationID string          `json:"conversationId"`
	Role           string          `json:"role"` // user | assistant
	Parts          json.RawMessage `json:"parts"`
	Provider       string          `json:"provider,omitempty"`
	Model          string          `json:"model,omitempty"`
	InputTokens    int             `json:"inputTokens,omitempty"`
	OutputTokens   int             `json:"outputTokens,omitempty"`
	CreatedAt      time.Time       `json:"createdAt"`
}

// TurnStatus is how one turn of the assistant stands.
type TurnStatus string

const (
	TurnRunning     TurnStatus = "running"
	TurnDone        TurnStatus = "done"
	TurnFailed      TurnStatus = "failed"
	TurnStopped     TurnStatus = "stopped"     // the person stopped it
	TurnInterrupted TurnStatus = "interrupted" // the server stopped while it ran
)

// TurnInterruptedText is what a turn cut short by a restart says.
const TurnInterruptedText = "the server restarted while the assistant was working; send the message again to continue"

// AgentTurn is one stretch of work by the assistant on a message: when it
// began and ended, how, and why when it did not end well.
type AgentTurn struct {
	ID             string     `json:"id"`
	WorkspaceID    string     `json:"-"`
	ConversationID string     `json:"-"`
	UserID         string     `json:"-"`
	Status         TurnStatus `json:"status"`
	Error          string     `json:"error,omitempty"`
	// Reason is a short code for the kind of problem (quota, silent…), when known.
	Reason    string     `json:"reason,omitempty"`
	StartedAt time.Time  `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt,omitempty"`
}
