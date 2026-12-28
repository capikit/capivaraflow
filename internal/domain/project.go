package domain

import (
	"fmt"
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

// FindFolder finds a folder of a project by its path ("Reports/Daily"), its
// id, or its name when only one has it. The path wins, so what FolderPath
// gives always finds the same folder.
func FindFolder(fs []Folder, ref string) (Folder, error) {
	ref = strings.Trim(strings.TrimSpace(ref), "/")
	var byPath, byName []Folder
	for _, f := range fs {
		switch {
		case f.ID == ref:
			return f, nil
		case strings.EqualFold(FolderPath(fs, f.ID), ref):
			byPath = append(byPath, f)
		case strings.EqualFold(f.Name, ref):
			byName = append(byName, f)
		}
	}
	hits := byPath
	if len(hits) == 0 {
		hits = byName
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return Folder{}, ErrNotFound
	}
	var paths []string
	for _, f := range hits {
		paths = append(paths, FolderPath(fs, f.ID))
	}
	return Folder{}, fmt.Errorf("%d folders are named %q; use the path: %s", len(hits), ref, strings.Join(paths, ", "))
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
