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
