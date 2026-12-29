package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

// ImageBuild is an image capivaraflow builds itself, from a recipe (capivaraflow's
// YAML: what the image needs) or a Dockerfile, with the files of a volume
// as build context. Applications and jobs use it as local/<name>.
type ImageBuild struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	ProjectID   string `json:"projectId"`
	Name        string `json:"name"`
	// Exactly one of Recipe (YAML text) and Dockerfile.
	Recipe     string            `json:"recipe,omitempty"`
	Dockerfile string            `json:"dockerfile,omitempty"`
	Context    *BuildContext     `json:"context,omitempty"`
	Args       map[string]string `json:"args,omitempty"`

	// Outcome of the last build.
	Status  string     `json:"status"` // new | building | ready | failed
	ImageID string     `json:"imageId,omitempty"`
	BuiltAt *time.Time `json:"builtAt,omitempty"`
	// StartedAt is when the last build started: it tells one from the next.
	StartedAt *time.Time `json:"startedAt,omitempty"`
	// BuiltHash is the definition the image was built from; a different
	// definition makes the next apply build again.
	BuiltHash string `json:"builtHash,omitempty"`
	Error     string `json:"error,omitempty"`
	Log       string `json:"log,omitempty"` // the end of the last build's output
	Cached    int    `json:"cached,omitempty"`
	Steps     int    `json:"steps,omitempty"`

	CreatedBy string    `json:"createdBy,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// BuildContext is where COPY reads files: a folder of a volume.
type BuildContext struct {
	Volume string `json:"volume"`
	Path   string `json:"path,omitempty"`
	// Dockerfile: a Dockerfile inside the folder to build from, instead of
	// a recipe or a Dockerfile written in the definition (a repository's own).
	Dockerfile string `json:"dockerfile,omitempty"`
}

// FromContext says the definition builds from a Dockerfile kept in its
// context folder.
func (b ImageBuild) FromContext() bool { return b.Context != nil && b.Context.Dockerfile != "" }

// ImagePrefix names the images capivaraflow builds.
const ImagePrefix = "local/"

// Tag is the image name applications and jobs use.
func (b ImageBuild) Tag() string { return ImagePrefix + b.Name + ":latest" }

// Normalize validates the definition.
func (b *ImageBuild) Normalize() error {
	b.Name = strings.ToLower(strings.TrimSpace(b.Name))
	if !serviceNameRe.MatchString(b.Name) {
		return Invalid("name", "use lowercase letters, digits and dashes (like video-tools)")
	}
	b.Recipe, b.Dockerfile = strings.TrimSpace(b.Recipe), strings.TrimSpace(b.Dockerfile)
	if c := b.Context; c != nil {
		c.Volume = strings.TrimSpace(c.Volume)
		c.Path = strings.Trim(strings.TrimSpace(c.Path), "/")
		c.Dockerfile = strings.Trim(strings.TrimSpace(c.Dockerfile), "/")
		if c.Volume == "" {
			b.Context = nil
		} else if strings.Contains(c.Path, "..") || strings.Contains(c.Dockerfile, "..") {
			return Invalid("context", "the path must stay inside the volume")
		}
	}
	given := 0
	for _, set := range []bool{b.Recipe != "", b.Dockerfile != "", b.FromContext()} {
		if set {
			given++
		}
	}
	if given != 1 {
		return Invalid("recipe", "give one of: a recipe, a Dockerfile, or the Dockerfile's place in the files of a volume")
	}
	if b.Status == "" {
		b.Status = "new"
	}
	return nil
}

// DefinitionHash identifies what is built, so an unchanged definition is
// not built again.
func (b ImageBuild) DefinitionHash() string {
	raw, _ := json.Marshal(struct {
		Recipe, Dockerfile string
		Context            *BuildContext
		Args               map[string]string
	}{b.Recipe, b.Dockerfile, b.Context, b.Args})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}
