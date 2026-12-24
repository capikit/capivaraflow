package domain

import "time"

// Kinds of object an infrastructure event is about.
const (
	EventKindApplication = "application"
	EventKindJob         = "job"
	EventKindDomain      = "domain"
	// EventKindImage events are about a server image (shared by every
	// workspace, so recorded in each one with infrastructure).
	EventKindImage = "image"
)

// Types of infrastructure event: normal is routine, warning needs a look.
const (
	EventNormal  = "normal"
	EventWarning = "warning"
)

// Reasons of infrastructure events: short, CamelCase, stable words a
// person or a script can filter on.
const (
	ReasonPulling        = "Pulling"
	ReasonPulled         = "Pulled"
	ReasonStarted        = "Started"
	ReasonReady          = "Ready"
	ReasonUnhealthy      = "Unhealthy"
	ReasonRestarted      = "Restarted"
	ReasonBackOff        = "BackOff"
	ReasonScaledUp       = "ScaledUp"
	ReasonScaledDown     = "ScaledDown"
	ReasonRolloutStarted = "RolloutStarted"
	ReasonRolloutDone    = "RolloutDone"
	ReasonStopped        = "Stopped"
	ReasonAsleep         = "Asleep"
	ReasonWoken          = "Woken"
	ReasonFailed         = "Failed"
	ReasonSucceeded      = "Succeeded"
	ReasonTimedOut       = "TimedOut"
	ReasonKilled         = "Killed"
	ReasonBackoffRetry   = "BackoffRetry"
	ReasonSkipped        = "Skipped"
	ReasonQueued         = "Queued"
	ReasonReplaced       = "Replaced"
	ReasonCertIssued     = "CertIssued"
	ReasonCertFailed     = "CertFailed"
	ReasonImageRemoved   = "ImageRemoved"
)

// InfraEvent is something the system did to or noticed about an
// application, job or route, like a Kubernetes Event: the audit log says
// who changed what, events say what happened afterwards. Identical events
// (same object, type, reason and message) are merged: Count grows and
// LastSeen moves.
type InfraEvent struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	ProjectID   string    `json:"projectId,omitempty"`
	Kind        string    `json:"kind"`     // application | job | route | image
	ObjectID    string    `json:"objectId"` // the object's id
	ObjectName  string    `json:"objectName"`
	Type        string    `json:"type"` // normal | warning
	Reason      string    `json:"reason"`
	Message     string    `json:"message"`
	Count       int       `json:"count"`
	FirstSeen   time.Time `json:"firstSeen"`
	LastSeen    time.Time `json:"lastSeen"`
}

// Key identifies the events that are merged into one.
func (e InfraEvent) Key() string {
	return e.WorkspaceID + "\x00" + e.Kind + "\x00" + e.ObjectID + "\x00" + e.Type + "\x00" + e.Reason + "\x00" + e.Message
}

// InfraEventQuery filters events. Zero values mean "any".
type InfraEventQuery struct {
	WorkspaceID string
	Kind        string
	ObjectID    string
	Type        string
	Since       time.Time // last seen after
	Limit       int
}
