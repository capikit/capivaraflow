package domain

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// A room is a discussion of people and AI agents at the workspace level, apart
// from any workflow. Agents only talk in a room (no tools); a task assigned to
// one of them runs the workflow assistant once a person allowed to approve it
// does.

// Who is called when a person writes without any @mention.
const (
	RoomPlainEveryone = "everyone" // every agent answers once
	RoomPlainNobody   = "nobody"   // nobody: the line is for the people
)

// Room is a discussion of people and agents.
type Room struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId,omitempty"`
	// WorkflowID is set for a workflow's own room (one per workflow, shown
	// in its editor next to the assistant).
	WorkflowID string `json:"workflowId,omitempty"`
	Name        string `json:"name"`
	CreatedBy   string `json:"createdBy"`
	// PlainCalls says who answers a message with no @mention: everyone or nobody.
	PlainCalls string `json:"plainCalls"`
	// Acknowledged lists the AI providers (ids) someone confirmed may receive
	// the room's content; the panel asks before the first call to a new one.
	Acknowledged []string  `json:"acknowledged"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// RoomParticipant is an AI agent of a room: a name, a model and a short
// instruction (its role). People are not participants: every member of the
// workspace may read the room, and those who may edit may write.
type RoomParticipant struct {
	ID          string    `json:"id"`
	RoomID      string    `json:"roomId"`
	Name        string    `json:"name"`
	ProviderID  string    `json:"providerId"`
	Model       string    `json:"model,omitempty"`
	Instruction string    `json:"instruction,omitempty"`
	Position    int       `json:"position"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Room message authors, kinds and states.
const (
	RoomAuthorPerson = "person"
	RoomAuthorAgent  = "agent"

	RoomKindMessage = "message" // a line of the discussion
	RoomKindComment = "comment" // an agent's reply in a "comment on proposals" round
	RoomKindTask    = "task"    // the result of a task, brought back by its assignee

	RoomThinking = "thinking"
	RoomAnswered = "answered"
	RoomFailed   = "failed"
	RoomStopped  = "stopped"
)

// RoomMessage is one line of a room, in order (Seq).
type RoomMessage struct {
	ID         string `json:"id"`
	RoomID     string `json:"roomId"`
	Seq        int64  `json:"seq"`
	AuthorKind string `json:"authorKind"` // person | agent
	AuthorID   string `json:"authorId"`   // a user id or a participant id
	AuthorName string `json:"authorName"`
	Provider   string `json:"provider,omitempty"` // provider kind of an agent's answer
	Model      string `json:"model,omitempty"`
	Text       string `json:"text"`
	// ReplyTo is the message this one answers: the person's message an
	// agent was called by, or the message a person replied to.
	ReplyTo string `json:"replyTo,omitempty"`
	// RoundID groups the answers one message called for.
	RoundID string `json:"roundId,omitempty"`
	Kind    string `json:"kind"`
	// State of an agent's answer: thinking, answered, failed or stopped.
	State    string   `json:"state,omitempty"`
	Error    string   `json:"error,omitempty"`
	Decision bool     `json:"decision,omitempty"`
	Mentions []string `json:"mentions,omitempty"` // participant and user ids named with @
	TaskID   string   `json:"taskId,omitempty"`
	// InputTokens and OutputTokens count an agent's call.
	InputTokens  int       `json:"inputTokens,omitempty"`
	OutputTokens int       `json:"outputTokens,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

// Room task states.
const (
	TaskAssigned = "assigned"
	TaskRunning  = "running"
	// TaskQueued is approved and waits for another task on the same
	// workflow to finish: two assistants editing one graph would conflict.
	TaskQueued = "queued"
	TaskDone   = "done"
	TaskFailed = "failed"
)

// RoomTask is work given to one agent of a room. It runs only once the
// room's creator or a workspace administrator approves it, and only when it
// names a workflow (the assistant works on that workflow); otherwise it
// stays assigned.
type RoomTask struct {
	ID         string `json:"id"`
	RoomID     string `json:"roomId"`
	MessageID  string `json:"messageId,omitempty"`
	AssigneeID string `json:"assigneeId"`
	Scope      string `json:"scope"`
	WorkflowID string `json:"workflowId,omitempty"`
	State      string `json:"state"`
	CreatedBy  string `json:"createdBy"`
	ApprovedBy string `json:"approvedBy,omitempty"`
	// ConversationID is the assistant conversation the task runs in.
	ConversationID  string    `json:"conversationId,omitempty"`
	ResultMessageID string    `json:"resultMessageId,omitempty"`
	Error           string    `json:"error,omitempty"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// Limits of what a room holds.
const (
	RoomNameMax        = 120
	RoomAgentNameMax   = 40
	RoomInstructionMax = 2000
	RoomMessageMax     = 20000
	RoomScopeMax       = 8000
	RoomAgentsMax      = 8
)

var agentName = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}_.-]*$`)

// allWords call every agent of a room.
var allWords = map[string]bool{"all": true, "todos": true, "todas": true}

// ValidRoomAgentName checks an agent's name: one word (letters, digits,
// "_", "." and "-"), so "@Name" calls it, and not a word that calls everyone.
func ValidRoomAgentName(name string) error {
	if name == "" || utf8.RuneCountInString(name) > RoomAgentNameMax || !agentName.MatchString(name) {
		return Invalid("name", "use one word of letters and digits (also _ . -), up to 40 characters")
	}
	if allWords[strings.ToLower(name)] {
		return Invalid("name", "this word calls every agent; choose another name")
	}
	return nil
}

// RoomPerson is a member as mentions see them.
type RoomPerson struct {
	ID   string
	Name string
}

// Mentions are what a message calls: every agent (@all, @todos), some
// agents by name, and people (highlighted only, never calling an AI).
type Mentions struct {
	All    bool
	Agents []string // participant ids, in the order written
	// Called are the agents the message calls, in the order written: those
	// in the run of mentions that opens the message ("@Ana @Bia, what…"),
	// or the only agent named. Any other agent named is a reference
	// ("what do you think of @Bia's idea?") and calls nobody.
	Called []string
	People []string // user ids
	Any    bool     // some @word was written, known or not
}

// leadingGap reports whether the text between two mentions (or before the
// first) keeps them in the opening run: only spaces and , ; : between.
func leadingGap(s string) bool {
	return strings.TrimLeft(s, " \t\r\n,;:") == ""
}

var mention = regexp.MustCompile(`(^|[^\p{L}\p{N}_@])@([\p{L}\p{N}][\p{L}\p{N}_.-]*)`)

// ParseMentions finds the @mentions of a text. Agents are matched by name,
// people by their name without spaces or their first name (case is
// ignored). A name ending a sentence ("@Ana.") still counts.
func ParseMentions(text string, agents []RoomParticipant, people []RoomPerson) Mentions {
	var m Mentions
	seen := map[string]bool{}
	leading, prev := true, 0
	for _, idx := range mention.FindAllStringSubmatchIndex(text, -1) {
		g := []string{text[idx[0]:idx[1]], text[idx[2]:idx[3]], text[idx[4]:idx[5]]}
		at := idx[3] // where "@" is
		leading = leading && leadingGap(text[prev:at])
		prev = idx[5]
		word := strings.ToLower(strings.TrimRight(g[2], ".-_"))
		if word == "" {
			continue
		}
		m.Any = true
		if allWords[word] {
			m.All = true
			continue
		}
		found := false
		for _, a := range agents {
			if strings.ToLower(a.Name) == word {
				found = true
				if !seen[a.ID] {
					seen[a.ID] = true
					m.Agents = append(m.Agents, a.ID)
					if leading {
						m.Called = append(m.Called, a.ID)
					}
				}
				break
			}
		}
		if found {
			continue
		}
		for _, p := range people {
			full := strings.ToLower(strings.Join(strings.Fields(p.Name), ""))
			first := ""
			if f := strings.Fields(p.Name); len(f) > 0 {
				first = strings.ToLower(f[0])
			}
			if word == full || word == first {
				if !seen[p.ID] {
					seen[p.ID] = true
					m.People = append(m.People, p.ID)
				}
				break
			}
		}
	}
	if len(m.Called) == 0 && len(m.Agents) == 1 {
		m.Called = m.Agents
	}
	return m
}
