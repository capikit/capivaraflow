package build

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/signals"
)

// Recipe is capivaraflow's image recipe: what an image needs, not how to
// install it. It is simpler for people and models to write and check than
// a Dockerfile, and becomes the same Plan.
type Recipe struct {
	From       string            `json:"from" yaml:"from"`
	Packages   []string          `json:"packages,omitempty" yaml:"packages,omitempty"` // system packages: apt-get, apk or dnf, whichever the image has
	Pip        []string          `json:"pip,omitempty" yaml:"pip,omitempty"`
	Npm        []string          `json:"npm,omitempty" yaml:"npm,omitempty"` // installed globally
	Env        map[string]string `json:"env,omitempty" yaml:"env,omitempty"`
	Workdir    string            `json:"workdir,omitempty" yaml:"workdir,omitempty"`
	Copy       []CopySpec        `json:"copy,omitempty" yaml:"copy,omitempty"`   // from the build context
	Files      map[string]string `json:"files,omitempty" yaml:"files,omitempty"` // path -> content
	Run        []string          `json:"run,omitempty" yaml:"run,omitempty"`     // shell commands, in order, after the installs
	User       string            `json:"user,omitempty" yaml:"user,omitempty"`
	Expose     []int             `json:"expose,omitempty" yaml:"expose,omitempty"`
	Labels     map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Entrypoint []string          `json:"entrypoint,omitempty" yaml:"entrypoint,omitempty"`
	Cmd        []string          `json:"cmd,omitempty" yaml:"cmd,omitempty"`
	// StopSignal stops the image's containers instead of SIGTERM ("SIGQUIT").
	StopSignal string `json:"stopSignal,omitempty" yaml:"stopSignal,omitempty"`
}

// CopySpec copies a file or folder of the build context.
type CopySpec struct {
	From  string `json:"from" yaml:"from"`
	To    string `json:"to" yaml:"to"`
	Owner string `json:"owner,omitempty" yaml:"owner,omitempty"` // user[:group] inside the image
}

var (
	pkgRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_:~=-]*$`)
	pipRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\-\[\],]*([<>=!~]=?[A-Za-z0-9.*+!_-]+(,[<>=!~]=?[A-Za-z0-9.*+!_-]+)*)?$`)
	npmRe  = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*(@[A-Za-z0-9.^~<>=*|+-]+)?$`)
	userRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*(:[A-Za-z0-9_][A-Za-z0-9_.-]*)?$`)
)

// ParseRecipe reads a YAML recipe. Unknown keys are refused.
func ParseRecipe(src []byte) (Plan, Recipe, error) {
	var raw any
	if err := yaml.Unmarshal(src, &raw); err != nil {
		return Plan{}, Recipe{}, fmt.Errorf("recipe: %w", err)
	}
	js, err := json.Marshal(raw)
	if err != nil {
		return Plan{}, Recipe{}, fmt.Errorf("recipe: %w", err)
	}
	var r Recipe
	dec := json.NewDecoder(bytes.NewReader(js))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		if key, unknown := strings.CutPrefix(err.Error(), "json: unknown field "); unknown {
			return Plan{}, r, fmt.Errorf("recipe: there is no key %s; a recipe has %s", key, strings.Join(RecipeKeys(), ", "))
		}
		return Plan{}, r, fmt.Errorf("recipe: %w", err)
	}
	p, err := r.Plan()
	return p, r, err
}

// RecipeKeys are the keys a recipe may have, in the order of the reference.
func RecipeKeys() []string {
	t := reflect.TypeFor[Recipe]()
	out := make([]string, 0, t.NumField())
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		out = append(out, name)
	}
	return out
}

// Plan compiles the recipe. Installs run as root; user applies at the end.
func (r Recipe) Plan() (Plan, error) {
	if strings.TrimSpace(r.From) == "" {
		return Plan{}, fmt.Errorf("recipe: from is required (the image to start from)")
	}
	for _, list := range []struct {
		name  string
		items []string
		re    *regexp.Regexp
	}{{"packages", r.Packages, pkgRe}, {"pip", r.Pip, pipRe}, {"npm", r.Npm, npmRe}} {
		for _, it := range list.items {
			if !list.re.MatchString(it) {
				return Plan{}, fmt.Errorf("recipe: %s entry %q is not a package name", list.name, it)
			}
		}
	}
	if r.User != "" && !userRe.MatchString(r.User) {
		return Plan{}, fmt.Errorf("recipe: user %q must be name or name:group", r.User)
	}
	st := Stage{From: r.From, Line: 1}
	add := func(op, text string, s Step) {
		s.Op, s.Text = op, op+" "+text
		st.Steps = append(st.Steps, s)
	}
	for _, k := range sortedKeys(r.Env) {
		add("ENV", k+"="+r.Env[k], Step{Pairs: [][2]string{{k, r.Env[k]}}})
	}
	if r.Workdir != "" {
		add("WORKDIR", r.Workdir, Step{Args: []string{r.Workdir}})
	}
	if len(r.Packages) > 0 {
		add("RUN", "# packages: "+strings.Join(r.Packages, " "), Step{Args: []string{installScript(r.Packages)}})
	}
	if len(r.Pip) > 0 {
		add("RUN", "# pip: "+strings.Join(r.Pip, " "), Step{Args: []string{
			"(command -v python3 >/dev/null || { echo 'pip: this image has no python3; add it to packages or start from a python image' >&2; exit 1; }) && " +
				"{ python3 -m pip install --no-cache-dir --break-system-packages " + quoteAll(r.Pip) +
				" 2>/dev/null || python3 -m pip install --no-cache-dir " + quoteAll(r.Pip) + "; }"}})
	}
	if len(r.Npm) > 0 {
		add("RUN", "# npm: "+strings.Join(r.Npm, " "), Step{Args: []string{
			"(command -v npm >/dev/null || { echo 'npm: this image has no npm; add nodejs and npm to packages or start from a node image' >&2; exit 1; }) && " +
				"npm install -g --no-fund --no-audit " + quoteAll(r.Npm)}})
	}
	for _, c := range r.Copy {
		if c.From == "" || c.To == "" {
			return Plan{}, fmt.Errorf("recipe: copy needs from and to")
		}
		s := Step{Args: []string{c.From, c.To}, Flags: map[string]string{}}
		if c.Owner != "" {
			if !userRe.MatchString(c.Owner) {
				return Plan{}, fmt.Errorf("recipe: copy owner %q must be name or name:group", c.Owner)
			}
			s.Flags["chown"] = c.Owner
		}
		add("COPY", c.From+" "+c.To, s)
	}
	for _, p := range sortedKeys(r.Files) {
		if !path.IsAbs(p) {
			return Plan{}, fmt.Errorf("recipe: file %q needs an absolute path", p)
		}
		add("COPY", "<<file "+p, Step{Inline: map[string]string{"file": r.Files[p]}, Args: []string{p}})
	}
	for _, cmd := range r.Run {
		add("RUN", cmd, Step{Args: []string{cmd}})
	}
	if r.User != "" {
		add("USER", r.User, Step{Args: []string{r.User}})
	}
	for _, port := range r.Expose {
		if port < 1 || port > 65535 {
			return Plan{}, fmt.Errorf("recipe: port %d is not valid", port)
		}
		add("EXPOSE", strconv.Itoa(port), Step{Args: []string{strconv.Itoa(port)}})
	}
	for _, k := range sortedKeys(r.Labels) {
		add("LABEL", k+"="+r.Labels[k], Step{Pairs: [][2]string{{k, r.Labels[k]}}})
	}
	if len(r.Entrypoint) > 0 {
		add("ENTRYPOINT", strings.Join(r.Entrypoint, " "), Step{Args: r.Entrypoint, Exec: true})
	}
	if len(r.Cmd) > 0 {
		add("CMD", strings.Join(r.Cmd, " "), Step{Args: r.Cmd, Exec: true})
	}
	if r.StopSignal != "" {
		sig, err := signals.Normalize(r.StopSignal)
		if err != nil {
			return Plan{}, fmt.Errorf("recipe: stopSignal: %w", err)
		}
		add("STOPSIGNAL", sig, Step{Args: []string{sig}})
	}
	return Plan{Args: map[string]string{}, Stages: []Stage{st}}, nil
}

// installScript installs system packages with the image's package manager.
func installScript(pkgs []string) string {
	p := quoteAll(pkgs)
	return "set -e; " +
		"if command -v apt-get >/dev/null; then export DEBIAN_FRONTEND=noninteractive; " +
		// apt downloads as _apt; a server without user ranges has only root
		// in containers, and the container is the sandbox anyway.
		"apt-get -o APT::Sandbox::User=root update && apt-get -o APT::Sandbox::User=root install -y --no-install-recommends " + p + " && rm -rf /var/lib/apt/lists/*; " +
		"elif command -v apk >/dev/null; then apk add --no-cache " + p + "; " +
		"elif command -v dnf >/dev/null; then dnf install -y " + p + " && dnf clean all; " +
		"elif command -v microdnf >/dev/null; then microdnf install -y " + p + " && microdnf clean all; " +
		"elif command -v yum >/dev/null; then yum install -y " + p + " && yum clean all; " +
		"else echo 'packages: this image has no apt-get, apk or dnf' >&2; exit 1; fi"
}

func quoteAll(items []string) string {
	q := make([]string, len(items))
	for i, it := range items {
		q[i] = "'" + strings.ReplaceAll(it, "'", `'\''`) + "'"
	}
	return strings.Join(q, " ")
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
