package domain

import "time"

// User is a person who can sign in.
type User struct {
	ID           string `json:"id"`
	Email        string `json:"email"`
	Name         string `json:"name"`
	PasswordHash string `json:"-"`
	IsAdmin      bool   `json:"isAdmin"`
	Locale       string `json:"locale"`
	// Welcomed: the person has seen (or skipped) the tour shown on the
	// first visit.
	Welcomed  bool      `json:"welcomed"`
	CreatedAt time.Time `json:"createdAt"`
}

// Workspace groups workflows, credentials and conversations.
type Workspace struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	// System marks capivaraflow's own workspace (see SystemWorkspaceID).
	System bool `json:"system,omitempty"`
}

// SystemWorkspaceID is the workspace of capivaraflow itself, as kube-system is a
// cluster's own namespace: it holds what serves the instance (the route of
// the panel) and what its administrators run for everyone. It has no
// members: every instance administrator is its owner, and nobody else sees
// it.
const SystemWorkspaceID = "system"

// Role is a member's role inside a workspace.
type Role string

const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleEditor Role = "editor"
	RoleViewer Role = "viewer"
)

// Member links a user to a workspace with a role.
type Member struct {
	WorkspaceID string    `json:"workspaceId"`
	UserID      string    `json:"userId"`
	Role        Role      `json:"role"`
	CreatedAt   time.Time `json:"createdAt"`
	User        *User     `json:"user,omitempty"`
}

// WorkspaceWithRole is a workspace as seen by one of its members.
type WorkspaceWithRole struct {
	Workspace
	Role Role `json:"role"`
}

// Action is something a member may try to do in a workspace.
type Action string

const (
	ActView            Action = "view"
	ActEdit            Action = "edit" // workflows, conversations, executions
	ActManageCreds     Action = "credentials"
	ActManageMembers   Action = "members"
	ActManageWorkspace Action = "workspace"
)

var rolePerms = map[Role]map[Action]bool{
	RoleOwner:  {ActView: true, ActEdit: true, ActManageCreds: true, ActManageMembers: true, ActManageWorkspace: true},
	RoleAdmin:  {ActView: true, ActEdit: true, ActManageCreds: true, ActManageMembers: true},
	RoleEditor: {ActView: true, ActEdit: true},
	RoleViewer: {ActView: true},
}

// Can reports whether the role allows the action.
func (r Role) Can(a Action) bool { return rolePerms[r][a] }

// Valid reports whether r is a known role.
func (r Role) Valid() bool { _, ok := rolePerms[r]; return ok }
