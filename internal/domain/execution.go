package domain

import (
	"encoding/json"
	"time"
)

// ExecStatus is the lifecycle state of an execution or node run.
type ExecStatus string

const (
	StatusQueued   ExecStatus = "queued"
	StatusRunning  ExecStatus = "running"
	StatusSuccess  ExecStatus = "success"
	StatusError    ExecStatus = "error"
	StatusCanceled ExecStatus = "canceled"
	StatusSkipped  ExecStatus = "skipped"
	StatusWaiting  ExecStatus = "waiting"
)

// Finished reports whether the status is terminal.
func (s ExecStatus) Finished() bool {
	return s == StatusSuccess || s == StatusError || s == StatusCanceled
}

// ExecMode tells what started an execution.
type ExecMode string

const (
	ModeManual   ExecMode = "manual"
	ModeSchedule ExecMode = "schedule"
	ModeWebhook  ExecMode = "webhook"
	ModeAgent    ExecMode = "agent"
	ModeSubflow  ExecMode = "subworkflow" // called by another workflow
	ModeForm     ExecMode = "form"        // a hosted form was sent
	ModeError    ExecMode = "error"       // another workflow failed
)

// Execution is one run of a workflow.
type Execution struct {
	ID          string         `json:"id"`
	WorkspaceID string         `json:"workspaceId"`
	WorkflowID  string         `json:"workflowId"`
	VersionID   *string        `json:"versionId"`
	Status      ExecStatus     `json:"status"`
	Mode        ExecMode       `json:"mode"`
	Graph       Graph          `json:"graph"`
	TriggerData map[string]any `json:"triggerData,omitempty"`
	StartNode   string         `json:"startNode,omitempty"`
	// Check makes the run a rehearsal: steps that only read run as usual,
	// steps that change something report what they would do without doing
	// it, and the rest are skipped. Plan is what it found (see PlanOf).
	Check bool       `json:"check,omitempty"`
	Plan  []PlanStep `json:"plan,omitempty"`
	// Input, when set, replaces TriggerData as the start items. It is used
	// for workflows called by other workflows and is not persisted.
	Input      []Item     `json:"-"`
	Error      string     `json:"error,omitempty"`
	CreatedBy  string     `json:"createdBy,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	StartedAt  *time.Time `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	NodeRuns   []NodeRun  `json:"nodeRuns,omitempty"`
}

// Item is one record flowing between nodes.
type Item = map[string]any

// NodeRun stores the input, output and outcome of one node in an execution.
type NodeRun struct {
	ID          string            `json:"id"`
	ExecutionID string            `json:"executionId"`
	NodeID      string            `json:"nodeId"`
	NodeName    string            `json:"nodeName"`
	Status      ExecStatus        `json:"status"`
	Input       []Item            `json:"input"`
	Output      map[string][]Item `json:"output"`
	Error       string            `json:"error,omitempty"`
	StartedAt   time.Time         `json:"startedAt"`
	FinishedAt  *time.Time        `json:"finishedAt"`
	DurationMs  int64             `json:"durationMs"`
	Logs        []LogLine         `json:"logs,omitempty"`
	// Check, in a check run: "planned" (the step said what it would
	// change) or "skipped" (it changes things and cannot say; not run).
	Check string `json:"check,omitempty"`
}

// PausedStep is one thing a run that waits remembers, so that it goes on
// after the server restarts: where in the run it was, and what happened there
// (JSON, see engine/kept.go).
type PausedStep struct {
	ID   string
	Path string
	Data json.RawMessage
}

// How a step took part in a check run.
const (
	CheckPlanned = "planned"
	CheckSkipped = "skipped"
)
