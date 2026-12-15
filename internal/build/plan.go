// Package build turns image recipes into build plans: a Dockerfile, for
// projects that already have one, or capivaraflow's YAML recipe, which the
// assistant and the interface write. Both become the same Plan, which the
// container engine runs (see container.Native.Build).
package build

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Plan is a build: one or more stages, the last one is the image.
type Plan struct {
	Args   map[string]string // ARGs declared before the first FROM
	Stages []Stage
}

// Stage starts from an image (or an earlier stage) and applies steps.
type Stage struct {
	Name  string
	From  string
	Line  int
	Steps []Step
}

// Step is one instruction.
type Step struct {
	Op    string            // RUN COPY ADD ENV WORKDIR USER CMD ENTRYPOINT EXPOSE LABEL ARG SHELL STOPSIGNAL VOLUME
	Args  []string          // shell form: one element; exec form: the array
	Exec  bool              // JSON (exec) form
	Flags map[string]string // --from, --chown, --chmod, --mount...
	Pairs [][2]string       // ENV and LABEL key/values, ARG name/default
	// Inline holds heredoc files of COPY (name -> content) and inline
	// files of a recipe.
	Inline map[string]string
	Line   int
	Text   string // the instruction as written (for logs and cache keys)
}

// Last returns the final stage.
func (p Plan) Last() Stage { return p.Stages[len(p.Stages)-1] }

// StageIndex finds an earlier stage by name or number.
func (p Plan) StageIndex(ref string, before int) (int, bool) {
	for i := 0; i < before; i++ {
		if p.Stages[i].Name != "" && strings.EqualFold(p.Stages[i].Name, ref) {
			return i, true
		}
		if fmt.Sprint(i) == ref {
			return i, true
		}
	}
	return 0, false
}

// parseExec reads the JSON form ["a", "b"]; ok is false for shell form.
func parseExec(s string) ([]string, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "[") {
		return nil, false
	}
	var out []string
	if json.Unmarshal([]byte(s), &out) != nil {
		return nil, false
	}
	return out, true
}
