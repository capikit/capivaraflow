// Package modules loads node modules: integrations described by a
// module.yaml (and optional JavaScript), installed at run time instead of
// compiled into capivaraflow. A module's steps run either as a declarative HTTP
// request built from their settings or as a sandboxed script; both reach
// only the hosts the module declares.
package modules

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/nodes"
	"capivaraflow/internal/update"
)

// Manifest is a module.yaml.
type Manifest struct {
	Module      string `json:"module"` // id: lowercase letters, digits, dashes
	Version     string `json:"version"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Product     string `json:"product,omitempty"`
	// Icon is a .svg file of the module (its logo) or the name of a line icon.
	Icon string `json:"icon,omitempty"`
	// IconDark is the logo for the dark theme, when Icon does not read there.
	IconDark string `json:"iconDark,omitempty"`
	// Brand is the product's logo as a simple-icons slug ("stripe"); the
	// interface draws it instead of Icon when it has that logo.
	Brand   string `json:"brand,omitempty"`
	License string `json:"license,omitempty"`
	// Needs is the oldest capivaraflow that runs this version (0.2.0).
	Needs       string           `json:"needs,omitempty"`
	Hosts       []string         `json:"hosts"` // the only hosts it may call; "*.example.com" for subdomains
	Credentials []CredentialSpec `json:"credentials,omitempty"`
	Nodes       []NodeSpec       `json:"nodes"`
	// Triggers start workflows from the service's webhook calls.
	Triggers []TriggerSpec `json:"triggers,omitempty"`

	logo, logoDark string     // where the interface gets the module's own logo
	community      bool       // not one of the official modules
	doc            *yaml.Node // the file it comes from, while it is checked
}

// CredentialSpec declares a kind of secret the module's steps use.
type CredentialSpec struct {
	Name        string            `json:"name"`
	DisplayName string            `json:"displayName"`
	Fields      []nodes.ParamSpec `json:"fields"`
	// OAuth makes it a connection that signs in to an account. The client ID
	// and secret fields are added by capivaraflow; Fields holds any others.
	OAuth *nodes.OAuthSpec `json:"oauth,omitempty"`
	// HostFrom names the field that holds the address of the person's own
	// server (https://jenkins.example.com): steps with this connection may
	// call that server too, besides Hosts.
	HostFrom string `json:"hostFrom,omitempty"`
	// SkipTLSFrom names a yes/no field: when on, the certificate of that
	// server is not checked (a server of one's own with a private one).
	SkipTLSFrom string `json:"skipTLSFrom,omitempty"`
	// As is the connection type's full name, for an official module that took
	// the place of something built in: what is saved keeps working.
	As string `json:"as,omitempty"`
}

// NodeSpec declares one step type. It runs Request or Script.
type NodeSpec struct {
	Type        string            `json:"type"` // the step type is <module>.<type>
	DisplayName string            `json:"displayName"`
	Description string            `json:"description"`
	Category    string            `json:"category,omitempty"`
	Icon        string            `json:"icon,omitempty"`
	Risk        nodes.Risk        `json:"risk,omitempty"`
	Credential  string            `json:"credential,omitempty"`
	Params      []nodes.ParamSpec `json:"params,omitempty"`
	AgentHints  string            `json:"agentHints,omitempty"`
	Request     *RequestSpec      `json:"request,omitempty"`
	Script      string            `json:"script,omitempty"` // a .js file of the module
	// MaxMinutes is how long the script may run (default 5), for one that
	// waits for a job to finish with sleep(seconds).
	MaxMinutes int    `json:"maxMinutes,omitempty"`
	As         string `json:"as,omitempty"` // the step type's full name (see CredentialSpec.As)
}

// RequestSpec is an HTTP request built from the step's settings. Every
// string may hold {{ }} expressions that see params, credential and $json;
// Output sees response too.
type RequestSpec struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Query   map[string]string `json:"query,omitempty"`
	Body    any               `json:"body,omitempty"`
	// Output picks what the step passes on, e.g. "{{ response.body.data }}".
	// An array becomes one item per element. Default: the response body.
	Output string `json:"output,omitempty"`
}

var idRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`)
var brandRe = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)

// maxScriptMinutes bounds MaxMinutes; the run itself may be stopped before.
const maxScriptMinutes = 24 * 60

var typeRe = regexp.MustCompile(`^[a-z][a-zA-Z0-9_]{0,39}$`)

// Parse reads and checks a module.yaml.
func Parse(data []byte) (Manifest, error) {
	// Through JSON, so settings use the same names as everywhere else
	// (showIf, noExpr...), and unknown keys are refused.
	var raw any
	var doc yaml.Node
	if err := cmp.Or(yaml.Unmarshal(data, &raw), yaml.Unmarshal(data, &doc)); err != nil {
		return Manifest{}, fmt.Errorf("module.yaml: %w", err)
	}
	js, err := json.Marshal(raw)
	if err != nil {
		return Manifest{}, fmt.Errorf("module.yaml: %w", err)
	}
	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(js))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		if at := located(&doc, reflect.TypeFor[Manifest]()); at != nil {
			err = at
		}
		return m, fmt.Errorf("module.yaml: %w", err)
	}
	m.doc = &doc
	err = m.check()
	m.doc = nil
	return m, err
}

func (m *Manifest) check() error {
	if !idRe.MatchString(m.Module) {
		return fmt.Errorf("module: %q must be 2-40 lowercase letters, digits or dashes, starting with a letter", m.Module)
	}
	if m.Version == "" || m.Name == "" {
		return fmt.Errorf("module %s: version and name are required", m.Module)
	}
	if m.Needs != "" && !update.Valid(m.Needs) {
		return fmt.Errorf("module %s: needs: %q is not a version of capivaraflow, such as 0.2.0", m.Module, m.Needs)
	}
	if len(m.Nodes) == 0 && len(m.Triggers) == 0 {
		return fmt.Errorf("module %s: it declares no nodes", m.Module)
	}
	if m.Brand != "" && !brandRe.MatchString(m.Brand) {
		return fmt.Errorf("module %s: brand %q must be a simple-icons slug (lowercase letters and digits)", m.Module, m.Brand)
	}
	if isLogo(m.Icon) || m.IconDark != "" {
		for _, name := range []string{m.Icon, m.IconDark} {
			if err := checkLogoName(name); err != nil {
				return fmt.Errorf("module %s: icon %w", m.Module, err)
			}
		}
	}
	for _, h := range m.Hosts {
		if h == "" || strings.ContainsAny(h, "/: ") || h == "*" || strings.Count(h, "*") > 1 || (strings.Contains(h, "*") && !strings.HasPrefix(h, "*.")) {
			return fmt.Errorf("module %s: host %q must be a name such as api.example.com or *.example.com", m.Module, h)
		}
	}
	creds, own := map[string]bool{}, map[string]bool{}
	for _, c := range m.Credentials {
		if !typeRe.MatchString(c.Name) || (len(c.Fields) == 0 && c.OAuth == nil) {
			return fmt.Errorf("module %s: credential %q needs a name and fields", m.Module, c.Name)
		}
		if o := c.OAuth; o != nil {
			for _, u := range []string{o.AuthURL, o.TokenURL} {
				// Plain HTTP only for this machine, while developing (as for requests).
				if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://localhost:") && !strings.HasPrefix(u, "http://127.0.0.1:") {
					return fmt.Errorf("module %s: credential %q: oauth needs authUrl and tokenUrl over https", m.Module, c.Name)
				}
			}
			if o.ClientAuth != "" && o.ClientAuth != "body" && o.ClientAuth != "header" {
				return fmt.Errorf("module %s: credential %q: oauth clientAuth is body or header", m.Module, c.Name)
			}
			for _, f := range c.Fields {
				if f.Name == "clientId" || f.Name == "clientSecret" || f.Name == "accessToken" {
					return fmt.Errorf("module %s: credential %q: %s is added by capivaraflow for oauth", m.Module, c.Name, f.Name)
				}
			}
		}
		fields := map[string]nodes.ParamType{}
		for _, f := range c.Fields {
			fields[f.Name] = f.Type
		}
		if _, ok := fields[c.HostFrom]; c.HostFrom != "" && !ok {
			return fmt.Errorf("module %s: credential %q: hostFrom %q is not one of its fields", m.Module, c.Name, c.HostFrom)
		}
		if c.SkipTLSFrom != "" && (c.HostFrom == "" || fields[c.SkipTLSFrom] != nodes.TBoolean) {
			return fmt.Errorf("module %s: credential %q: skipTLSFrom names a yes/no field, and needs hostFrom", m.Module, c.Name)
		}
		creds[c.Name] = true
		own[c.Name] = c.HostFrom != ""
	}
	seen := map[string]bool{}
	for i, n := range m.Nodes {
		where := fmt.Sprintf("module %s, node %q%s", m.Module, n.Type, m.at("nodes", n.Type))
		if !typeRe.MatchString(n.Type) || seen[n.Type] {
			return fmt.Errorf("%s: type must be unique letters and digits", where)
		}
		seen[n.Type] = true
		if n.DisplayName == "" || n.Description == "" {
			return fmt.Errorf("%s: displayName and description are required", where)
		}
		if (n.Request == nil) == (n.Script == "") {
			return fmt.Errorf("%s: give either request or script", where)
		}
		if n.Request != nil && (n.Request.URL == "" || n.Request.Method == "") {
			return fmt.Errorf("%s: request needs method and url", where)
		}
		if n.Script != "" && (strings.Contains(n.Script, "..") || strings.HasPrefix(n.Script, "/") || !strings.HasSuffix(n.Script, ".js")) {
			return fmt.Errorf("%s: script must be a .js file inside the module", where)
		}
		if n.Credential != "" && !creds[n.Credential] {
			return fmt.Errorf("%s: credential %q is not declared", where, n.Credential)
		}
		if err := nodes.CheckAdvanced(n.Params); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		if n.MaxMinutes < 0 || n.MaxMinutes > maxScriptMinutes || (n.MaxMinutes > 0 && n.Script == "") {
			return fmt.Errorf("%s: maxMinutes is 1 to %d, for a script", where, maxScriptMinutes)
		}
		if len(m.Hosts) == 0 && !own[n.Credential] {
			return fmt.Errorf("module %s: list the hosts its steps call in hosts", m.Module)
		}
		switch n.Risk {
		case "":
			m.Nodes[i].Risk = nodes.RiskWrite
		case nodes.RiskRead, nodes.RiskWrite, nodes.RiskDestructive:
		default:
			return fmt.Errorf("%s: risk must be read, write or destructive", where)
		}
	}
	return m.checkTriggers(creds, seen)
}

// CredentialType is the name a module credential is registered under.
func (m Manifest) CredentialType(name string) string {
	for _, c := range m.Credentials {
		if c.Name == name && c.As != "" {
			return c.As
		}
	}
	return m.Module + "." + name
}

// typeOf is the step type a node or trigger is registered under.
func (m Manifest) typeOf(name, as string) string {
	if as != "" {
		return as
	}
	return m.Module + "." + name
}

// borrowed lists the names from before modules that the module answers to.
func (m Manifest) borrowed() []string {
	var out []string
	for _, c := range m.Credentials {
		out = append(out, c.As)
	}
	for _, n := range m.Nodes {
		out = append(out, n.As)
	}
	for _, t := range m.Triggers {
		out = append(out, t.As)
	}
	return slices.DeleteFunc(out, func(s string) bool { return s == "" })
}

func (m Manifest) credential(name string) CredentialSpec {
	for _, c := range m.Credentials {
		if c.Name == name {
			return c
		}
	}
	return CredentialSpec{}
}

// Allowed reports whether the module may call host.
func (m Manifest) Allowed(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, h := range m.Hosts {
		h = strings.ToLower(h)
		if h == host || (strings.HasPrefix(h, "*.") && strings.HasSuffix(host, h[1:])) {
			return true
		}
	}
	return false
}
