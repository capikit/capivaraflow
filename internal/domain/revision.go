package domain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"time"
)

// Application revisions work like a Kubernetes Deployment's ReplicaSet
// history (`kubectl rollout history/undo`), reduced: every change to what an
// application's replicas run (its template: image, command, environment,
// ports, volumes, checks, configuration, stop and log settings) is stored as
// a numbered revision with the whole definition, who made it and from where.
// Scaling and stopping change no revision, as in Kubernetes. Going back to
// an older revision makes a new one with its definition; the older entry
// with the same template is dropped, so each template appears once.

// RevisionsKept is how many revisions each application keeps.
const RevisionsKept = 10

// Where a revision came from.
const (
	RevisionForm         = "form"          // the Infrastructure page
	RevisionCLI          = "cli"           // capi infra / ctl
	RevisionYAML         = "yaml"          // an applied file
	RevisionWorkflow     = "workflow"      // the Service step
	RevisionAssistant    = "assistant"     // the AI assistant
	RevisionRestart      = "restart"       // a rolling restart
	RevisionRollback     = "rollback"      // someone went back to an older revision
	RevisionAutoRollback = "auto-rollback" // the orchestrator went back after a failed rollout
	RevisionAPI          = "api"           // the REST API, no more specific
	RevisionMCP          = "mcp"           // an external agent over MCP
)

// Rollout states, of a revision and of an application's status.
const (
	RolloutProgressing = "progressing" // the revision's replicas are being started
	RolloutComplete    = "complete"    // every replica it wants is ready
	RolloutFailed      = "failed"      // it did not get ready in time or its replicas kept crashing
	RolloutRolledBack  = "rolled-back" // status only: the current revision undid a failed one
	RolloutReplaced    = "replaced"    // a newer revision came before it finished
)

// DefaultProgressDeadline is how long a rollout may go without a new ready
// replica before it fails (Kubernetes' progressDeadlineSeconds default).
const DefaultProgressDeadline = 600

// ServiceRevision is one numbered definition of an application.
type ServiceRevision struct {
	ID          string  `json:"id"`
	ServiceID   string  `json:"serviceId"`
	WorkspaceID string  `json:"workspaceId"`
	Number      int     `json:"number"`
	Spec        Service `json:"spec"`
	// Template fingerprints what the replicas run (TemplateHash).
	Template string `json:"template"`
	Source   string `json:"source"`
	Actor    string `json:"actor,omitempty"` // a user id, or "system"
	// ActorName is filled by the API for display.
	ActorName string `json:"actorName,omitempty"`
	// Changes names what differs from the revision before it (see
	// ChangedFields); empty for the first.
	Changes []string `json:"changes"`
	// RestoredFrom is the revision whose definition a rollback brought back.
	RestoredFrom int `json:"restoredFrom,omitempty"`
	// State is the rollout state of this revision; Reason says why it
	// failed or, for an automatic rollback, why it happened.
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	// ImageID is the image its copies run: what the image's name stood for
	// when the first of them started. The name may be another image's by now
	// (a build gives it to the new one), so all of its copies, and those of
	// a version brought back, start from this one.
	ImageID   string    `json:"imageId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// RolloutPolicy says when a rolling update has failed and what happens
// then (Kubernetes' progressDeadlineSeconds, plus a rollback Kubernetes
// leaves to the user).
type RolloutPolicy struct {
	// ProgressDeadlineSec: a rollout fails when no new replica becomes
	// ready for this long; 0 means DefaultProgressDeadline.
	ProgressDeadlineSec int `json:"progressDeadlineSec,omitempty"`
	// AutoRollback: a failed rollout goes back to the last revision that
	// completed; nil means true.
	AutoRollback *bool `json:"autoRollback,omitempty"`
}

// Deadline resolves the default.
func (p RolloutPolicy) Deadline() time.Duration {
	return time.Duration(positiveOr(p.ProgressDeadlineSec, DefaultProgressDeadline)) * time.Second
}

// RollsBack reports whether a failed rollout goes back.
func (p RolloutPolicy) RollsBack() bool { return p.AutoRollback == nil || *p.AutoRollback }

func (p *RolloutPolicy) normalize() error {
	if p.ProgressDeadlineSec < 0 || p.ProgressDeadlineSec > 86400 {
		return Invalid("progressDeadlineSec", "between 0 (the default, 600 seconds) and 86400 seconds")
	}
	if p.AutoRollback != nil && *p.AutoRollback {
		p.AutoRollback = nil // the default is stored as absent
	}
	return nil
}

// RolloutStatus is the state of an application's current revision.
type RolloutStatus struct {
	Revision int    `json:"revision"`
	State    string `json:"state"`
	Reason   string `json:"reason,omitempty"`
	// RestoredFrom: with State rolled-back, the revision brought back.
	RestoredFrom int `json:"restoredFrom,omitempty"`
	// Refused is the revision given up on: with State failed this one, with
	// rolled-back the one before it. Lines are the last ones its copy wrote,
	// kept until the server stops.
	Refused int      `json:"refused,omitempty"`
	Lines   []string `json:"lines,omitempty"`
}

// TemplateHash fingerprints what an application's replicas run: a change
// makes a new revision. Replicas, stopped and the rollout policy are left
// out, as Kubernetes leaves replicas out of the pod template.
func (s Service) TemplateHash() string {
	b, _ := json.Marshal(struct {
		Spec    string
		Ports   []ServicePort
		Health  *ServiceHealth
		Restart string
		Config  string
		Limits  string
	}{s.SpecHash(), s.Ports, s.Health, s.Restart, configKey(s.SecretEnv, s.Files), s.LimitsKey()})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// ChangedFields names what differs between two definitions of an
// application, for the history: image, command, env, ports, volumes,
// network, resources, health, config, lifecycle, runtime, restart-policy, restart.
func ChangedFields(prev, next Service) []string {
	out := []string{}
	add := func(name string, a, b any) {
		if !reflect.DeepEqual(a, b) {
			out = append(out, name)
		}
	}
	add("image", prev.Image, next.Image)
	add("command", prev.Command, next.Command)
	add("env", emptyNil(prev.Env), emptyNil(next.Env))
	add("ports", prev.Ports, next.Ports)
	add("volumes", prev.Volumes, next.Volumes)
	add("network", prev.Network, next.Network)
	add("resources", [2]any{prev.MemoryMB, prev.CPUs}, [2]any{next.MemoryMB, next.CPUs})
	add("health", prev.Health, next.Health)
	if configKey(prev.SecretEnv, prev.Files) != configKey(next.SecretEnv, next.Files) {
		out = append(out, "config")
	}
	add("lifecycle", prev.Lifecycle, next.Lifecycle)
	add("runtime", runtimeOrNil(prev.Runtime), runtimeOrNil(next.Runtime))
	add("helpers", prev.Helpers, next.Helpers)
	add("restart-policy", prev.Restart, next.Restart)
	if !timesEqual(prev.RestartedAt, next.RestartedAt) {
		out = append(out, "restart")
	}
	return out
}

func emptyNil(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}

func timesEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// FromRevision is the application s with the template of an older
// definition: identity, replicas, stopped, sleeping and the rollout policy
// stay s's own (a rollback does not scale or start an application).
func (s Service) FromRevision(old Service) Service {
	out := old
	out.ID, out.WorkspaceID, out.ProjectID, out.WorkflowID, out.Name = s.ID, s.WorkspaceID, s.ProjectID, s.WorkflowID, s.Name
	out.Replicas, out.Stopped, out.RolloutPolicy = s.Replicas, s.Stopped, s.RolloutPolicy
	out.Template, out.With, out.Login = s.Template, s.With, s.Login
	out.SleepAfterMin, out.Publish = s.SleepAfterMin, s.Publish // like replicas: not part of a revision
	out.CreatedBy, out.CreatedAt, out.UpdatedAt, out.Revision = s.CreatedBy, s.CreatedAt, s.UpdatedAt, s.Revision
	return out
}

// RevisionInfo says who changes an application and from where; the store
// records it with the revision the change makes.
type RevisionInfo struct {
	Source       string
	Actor        string
	RestoredFrom int
	Reason       string
	// ImageID is, when a version is brought back, the image it ran.
	ImageID string
}

type revisionInfoKey struct{}

// WithRevisionInfo attaches who and where to the changes made with ctx.
func WithRevisionInfo(ctx context.Context, info RevisionInfo) context.Context {
	return context.WithValue(ctx, revisionInfoKey{}, info)
}

// RevisionInfoFrom returns what WithRevisionInfo attached, and whether
// anything was.
func RevisionInfoFrom(ctx context.Context) (RevisionInfo, bool) {
	info, ok := ctx.Value(revisionInfoKey{}).(RevisionInfo)
	return info, ok
}

// IsRollback reports whether the changes made with ctx bring back an older
// revision: its definition is then taken exactly as it was, restart time
// included, so the replicas it had match it again.
func IsRollback(ctx context.Context) bool {
	info, _ := RevisionInfoFrom(ctx)
	return info.Source == RevisionRollback || info.Source == RevisionAutoRollback
}
