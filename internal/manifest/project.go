package manifest

import (
	"bytes"
	"strings"

	"go.yaml.in/yaml/v3"
)

// FileProject is the project an app or infrastructure file names (project:, by
// name), or "" when it names none.
func FileProject(data []byte) string {
	var top struct {
		Project string `yaml:"project"`
	}
	if yaml.Unmarshal(data, &top) != nil {
		return ""
	}
	return strings.TrimSpace(top.Project)
}

// WithProject writes project: NAME into an exported infrastructure file,
// right under its first line (the kind and name); "" leaves it as it is.
func WithProject(data []byte, project string) []byte {
	if project == "" {
		return data
	}
	line, err := yaml.Marshal(map[string]string{"project": project})
	if err != nil {
		return data
	}
	first, rest, _ := bytes.Cut(data, []byte("\n"))
	out := append(append(append([]byte{}, first...), '\n'), line...)
	return append(out, rest...)
}
