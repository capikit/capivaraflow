package domain

import (
	"strings"
	"time"
)

// Project groups related work inside a workspace, like a repository: folders
// and items (workflows today; apps and stacks later).
type Project struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Folder is a directory inside a project. ParentID is empty at the root.
type Folder struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	ParentID  string    `json:"parentId"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

// DefaultProjectName names the project every workspace starts with.
const DefaultProjectName = "General"

// ValidName checks a project or folder name.
func ValidName(field, name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", Invalid(field, "required")
	case len(name) > 200:
		return "", Invalid(field, "too long")
	case strings.ContainsAny(name, "/\\"):
		return "", Invalid(field, "cannot contain / or \\")
	}
	return name, nil
}

// FolderCycle reports whether moving folder id under newParent would put it
// inside itself. parentOf maps folder ids to their parent id.
func FolderCycle(id, newParent string, parentOf map[string]string) bool {
	for p := newParent; p != ""; p = parentOf[p] {
		if p == id {
			return true
		}
	}
	return false
}

// FolderPath is a folder's place in its project, such as "Reports/Daily".
func FolderPath(fs []Folder, id string) string {
	byID := make(map[string]Folder, len(fs))
	for _, f := range fs {
		byID[f.ID] = f
	}
	var parts []string
	for seen := 0; id != "" && seen < 64; seen++ {
		f, ok := byID[id]
		if !ok {
			break
		}
		parts = append([]string{f.Name}, parts...)
		id = f.ParentID
	}
	return strings.Join(parts, "/")
}
