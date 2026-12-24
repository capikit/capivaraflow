package domain

import (
	"fmt"
	"regexp"
	"strings"
)

// Helper is one more program beside a container: it shares its network (it
// reaches the main container on localhost, and the other way around),
// hostname and processes' view, and the volumes both name. A helper that
// runs once (Once) runs to the end before the main container starts, in
// the order written, and must end well (exit code 0); the others run beside
// it the whole time, and one that ends ends the copy, which is then replaced
// like any copy that ends.
type Helper struct {
	Name    string            `json:"name"`
	Image   string            `json:"image"`
	Command []string          `json:"command,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Volumes []ServiceVolume   `json:"volumes,omitempty"`
	Once    bool              `json:"once,omitempty"`
}

// MaxHelpers is how many helpers a copy may have.
const MaxHelpers = 4

var (
	helperNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)
	envKeyRe     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// normalizeHelpers checks a copy's helpers.
func normalizeHelpers(workspaceID, network string, hs []Helper) ([]Helper, error) {
	if len(hs) == 0 {
		return nil, nil
	}
	if len(hs) > MaxHelpers {
		return nil, Invalid("helpers", fmt.Sprintf("at most %d helpers", MaxHelpers))
	}
	seen := map[string]bool{}
	for i := range hs {
		h := &hs[i]
		h.Name, h.Image = strings.ToLower(strings.TrimSpace(h.Name)), strings.TrimSpace(h.Image)
		if !helperNameRe.MatchString(h.Name) {
			return nil, Invalid("helpers", fmt.Sprintf("helper %d: a name of lowercase letters, digits and dashes, like log-shipper", i+1))
		}
		if seen[h.Name] {
			return nil, Invalid("helpers", "two helpers are named "+h.Name)
		}
		seen[h.Name] = true
		if h.Image == "" {
			return nil, Invalid("helpers", h.Name+": which image it runs")
		}
		if len(h.Command) == 0 {
			h.Command = nil
		}
		for k := range h.Env {
			if !envKeyRe.MatchString(k) {
				return nil, Invalid("helpers", fmt.Sprintf("%s: %q is not a variable name", h.Name, k))
			}
		}
		if len(h.Env) == 0 {
			h.Env = nil
		}
		for _, v := range h.Volumes {
			if v.Source == "" || !strings.HasPrefix(v.Target, "/") {
				return nil, Invalid("helpers", h.Name+": each volume needs a source and an absolute path in the container")
			}
		}
		if err := hostAccess(workspaceID, network, h.Volumes); err != nil {
			return nil, err
		}
		if len(h.Volumes) == 0 {
			h.Volumes = nil
		}
	}
	return hs, nil
}
