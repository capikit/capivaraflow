// Package resource is capivaraflow's infrastructure model as every interface
// sees it: the kinds of resources (container, service, domain, job,
// volume, secret, config, network, image, build), the one shape an object has
// in the REST API, YAML files, the CLI, MCP and the assistant, the verbs and
// actions each kind takes, and how a change is merged and compared.
//
// It holds no state and talks to nothing: internal/infra implements the
// verbs, and the interfaces read this catalog to offer exactly the same
// thing (a test fails when one of them falls behind).
package resource

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/domain"
)

// Object is one resource. Kind, name, project and labels are the same for
// every kind; Spec holds the kind's own fields (written next to them, not
// under a key, in YAML and JSON); Status and Meta are reported by the
// server and ignored when an object is written.
//
//	kind: container
//	name: api
//	project: Web shop
//	image: api:1.2
//	copies: 3
type Object struct {
	Kind    string            `json:"kind"`
	Name    string            `json:"name"`
	Project string            `json:"project,omitempty"`
	Labels  map[string]string `json:"labels,omitempty"`
	Spec    map[string]any    `json:"-"`
	Status  *Status           `json:"status,omitempty"`
	Meta    *Meta             `json:"meta,omitempty"`
}

// Meta is what the server knows about an object besides its spec.
type Meta struct {
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	CreatedBy string    `json:"createdBy,omitempty"`
	// Owner is the object this one belongs to and goes away with (a
	// container's copies and service): "container/api".
	Owner string `json:"owner,omitempty"`
	// ManagedBy is the workflow node that declares the object; changing it
	// anywhere else is refused (see Managed).
	ManagedBy *Managed `json:"managedBy,omitempty"`
	// ReleasedFrom is the workflow that declared it and let it go: it has
	// had no owner since (see infra's Orphans).
	ReleasedFrom string `json:"releasedFrom,omitempty"`
	// Version counts the changes of a secret's or config's data.
	Version int `json:"version,omitempty"`
}

// Managed names the workflow and node an object belongs to.
type Managed struct {
	Workflow     string `json:"workflow"`
	WorkflowName string `json:"workflowName,omitempty"`
	Node         string `json:"node"`
}

// Status is what an object is doing, in the same words for every kind.
type Status struct {
	// State: ready, progressing, failed, stopped, idle (a job between runs,
	// a volume, a secret) or unknown.
	State string `json:"state"`
	// Reason is a short code (ImageMissing, CrashLoop, NoReplicas...);
	// Message says it in a sentence.
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
	// Summary is the one-line view a list shows: "3/3 ready", "10.89.4.0/24".
	Summary string `json:"summary,omitempty"`
	// Details are the kind's own figures (replicas, endpoints, runs...).
	Details any `json:"details,omitempty"`
}

// States.
const (
	StateReady       = "ready"
	StateProgressing = "progressing"
	StateFailed      = "failed"
	StateStopped     = "stopped"
	StateIdle        = "idle"
	StateUnknown     = "unknown"
)

// reserved are the keys that are not part of a spec.
var reserved = map[string]bool{"kind": true, "name": true, "project": true, "labels": true, "status": true, "meta": true}

// MarshalJSON writes the spec's fields next to kind and name.
func (o Object) MarshalJSON() ([]byte, error) {
	m := make(map[string]any, len(o.Spec)+6)
	for k, v := range o.Spec {
		if !reserved[k] {
			m[k] = v
		}
	}
	m["kind"], m["name"] = o.Kind, o.Name
	if o.Project != "" {
		m["project"] = o.Project
	}
	if len(o.Labels) > 0 {
		m["labels"] = o.Labels
	}
	if o.Status != nil {
		m["status"] = o.Status
	}
	if o.Meta != nil {
		m["meta"] = o.Meta
	}
	return json.Marshal(m)
}

// UnmarshalJSON reads an object written either way: flat, or with the
// fields under spec: (what a Kubernetes user may type).
func (o *Object) UnmarshalJSON(b []byte) error {
	var m map[string]any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&m); err != nil {
		return err
	}
	if err := o.fromMap(m); err != nil {
		return err
	}
	// What the server reports comes back too (a client reads it); the
	// server ignores both when an object is written.
	var rep struct {
		Status *Status `json:"status"`
		Meta   *Meta   `json:"meta"`
	}
	if json.Unmarshal(b, &rep) == nil {
		o.Status, o.Meta = rep.Status, rep.Meta
	}
	return nil
}

func (o *Object) fromMap(m map[string]any) error {
	*o = Object{Spec: map[string]any{}}
	str := func(k string) (string, error) {
		v, ok := m[k]
		if !ok || v == nil {
			return "", nil
		}
		s, ok := v.(string)
		if !ok {
			return "", domain.Invalid(k, "write it as text")
		}
		return strings.TrimSpace(s), nil
	}
	var err error
	if o.Kind, err = str("kind"); err != nil {
		return err
	}
	o.Kind = strings.ToLower(o.Kind)
	if o.Name, err = str("name"); err != nil {
		return err
	}
	if o.Project, err = str("project"); err != nil {
		return err
	}
	if v, ok := m["labels"]; ok && v != nil {
		lm, ok := v.(map[string]any)
		if !ok {
			return domain.Invalid("labels", "write labels as key: value pairs")
		}
		o.Labels = map[string]string{}
		for k, lv := range lm {
			o.Labels[k] = labelValue(lv)
		}
	}
	for k, v := range m {
		if !reserved[k] {
			o.Spec[k] = v
		}
	}
	// The Kubernetes way: metadata: {name, labels} and the fields under
	// spec:.
	if md, ok := o.Spec["metadata"].(map[string]any); ok {
		delete(o.Spec, "metadata")
		if n, ok := md["name"].(string); ok && o.Name == "" {
			o.Name = n
		}
		if lm, ok := md["labels"].(map[string]any); ok {
			if o.Labels == nil {
				o.Labels = map[string]string{}
			}
			for k, lv := range lm {
				if _, set := o.Labels[k]; !set {
					o.Labels[k] = labelValue(lv)
				}
			}
		}
	}
	if inner, ok := o.Spec["spec"].(map[string]any); ok && len(o.Spec) == 1 {
		o.Spec = inner
	}
	return nil
}

// labelValue is a label's value as text (an empty value for none).
func labelValue(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// Ref is "kind/name".
func (o Object) Ref() string { return o.Kind + "/" + o.Name }

// Clean returns the object as it is written to a file: no status or meta.
func (o Object) Clean() Object {
	o.Status, o.Meta = nil, nil
	return o
}

// Decode reads one or more objects from YAML or JSON, separated by ---.
func Decode(data []byte) ([]Object, error) { return DecodeAs(data, "") }

// DecodeAs is Decode for a text about one kind (the changes of an edit):
// documents that do not say their kind are of that one.
func DecodeAs(data []byte, kind string) ([]Object, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, errors.New("the file is empty")
	}
	if data[0] == '[' { // a JSON list
		var list []Object
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, err
		}
		for i, o := range list {
			if o.Kind == "" && kind != "" {
				list[i].Kind, o.Kind = kind, kind
			}
			if o.Kind == "" {
				return nil, fmt.Errorf("item %d: say what it is with kind: (one of %s)", i+1, strings.Join(KindNames(), ", "))
			}
		}
		return list, nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var out []Object
	for i := 1; ; i++ {
		var raw any
		err := dec.Decode(&raw)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("document %d: %w", i, err)
		}
		if raw == nil {
			continue
		}
		m, ok := normalizeYAML(raw).(map[string]any)
		if !ok {
			return nil, fmt.Errorf("document %d: expected key: value pairs", i)
		}
		var o Object
		if err := o.fromMap(m); err != nil {
			return nil, fmt.Errorf("document %d: %w", i, err)
		}
		if o.Kind == "" {
			o.Kind = kind
		}
		if o.Kind == "" {
			return nil, fmt.Errorf("document %d: say what it is with kind: (one of %s)", i, strings.Join(KindNames(), ", "))
		}
		out = append(out, o)
	}
	if len(out) == 0 {
		return nil, errors.New("the file holds no resource")
	}
	return out, nil
}

// normalizeYAML turns YAML's map[string]any trees into JSON-like values
// (and its non-string keys into strings).
func normalizeYAML(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			t[k] = normalizeYAML(e)
		}
		return t
	case map[any]any:
		m := make(map[string]any, len(t))
		for k, e := range t {
			m[fmt.Sprint(k)] = normalizeYAML(e)
		}
		return m
	case []any:
		for i, e := range t {
			t[i] = normalizeYAML(e)
		}
		return t
	}
	return v
}

// EncodeYAML writes objects as a YAML file, one document each, with the
// fields in a stable, readable order (kind, name, project, labels first).
func EncodeYAML(objs ...Object) ([]byte, error) {
	var buf bytes.Buffer
	for i, o := range objs {
		if i > 0 {
			buf.WriteString("---\n")
		}
		n, err := o.yamlNode()
		if err != nil {
			return nil, err
		}
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if err := enc.Encode(n); err != nil {
			return nil, err
		}
		_ = enc.Close()
	}
	return buf.Bytes(), nil
}

func (o Object) yamlNode() (*yaml.Node, error) {
	n := &yaml.Node{Kind: yaml.MappingNode}
	add := func(k string, v any) error {
		var vn yaml.Node
		if err := vn.Encode(v); err != nil {
			return err
		}
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, &vn)
		return nil
	}
	_ = add("kind", o.Kind)
	_ = add("name", o.Name)
	if o.Project != "" {
		_ = add("project", o.Project)
	}
	if len(o.Labels) > 0 {
		_ = add("labels", o.Labels)
	}
	keys := make([]string, 0, len(o.Spec))
	for k := range o.Spec {
		keys = append(keys, k)
	}
	order := fieldOrder(o.Kind)
	rank := func(k string) int {
		if r, ok := order[k]; ok {
			return r
		}
		return len(order) // fields the kind does not know go last
	}
	sort.SliceStable(keys, func(i, j int) bool {
		a, b := rank(keys[i]), rank(keys[j])
		if a != b {
			return a < b
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		if err := add(k, plain(o.Spec[k])); err != nil {
			return nil, err
		}
	}
	// Status and meta with the names the API uses (through their JSON).
	if o.Status != nil {
		_ = add("status", asJSON(o.Status))
	}
	if o.Meta != nil {
		_ = add("meta", asJSON(o.Meta))
	}
	return n, nil
}

// asJSON is v as its JSON form (maps, lists and plain values).
func asJSON(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if dec.Decode(&out) != nil {
		return v
	}
	return plain(out)
}

// plain turns json.Number into an int or float, for YAML.
func plain(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		f, _ := t.Float64()
		return f
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, e := range t {
			m[k] = plain(e)
		}
		return m
	case []any:
		l := make([]any, len(t))
		for i, e := range t {
			l[i] = plain(e)
		}
		return l
	}
	return v
}

var nameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidName checks a resource name: lowercase letters, digits and dashes.
func ValidName(name string) error {
	if !nameRe.MatchString(name) {
		return domain.Invalid("name", "use lowercase letters, digits and dashes (like web or api-v2)")
	}
	return nil
}

var imageRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._/:@-]{0,254}$`)

// ValidImageName checks an image reference used as a name.
func ValidImageName(name string) error {
	if !imageRe.MatchString(name) {
		return domain.Invalid("name", "an image reference, like nginx:1.27-alpine or ghcr.io/me/app:2")
	}
	return nil
}

var domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// CleanName is a name of the kind as it is stored: without spaces around it,
// and a domain in lower case with no dot at its end. It is what a resource
// is looked for by, so that two ways of writing one name are one resource.
func (k Kind) CleanName(name string) string {
	name = strings.TrimSpace(name)
	if k.DomainNames {
		name = strings.TrimSuffix(strings.ToLower(name), ".")
	}
	return name
}

// ValidDomainName checks a domain used as a name (example.com,
// shop.localhost, *.example.com).
func ValidDomainName(name string) error {
	if len(name) > 128 || !domainRe.MatchString(strings.TrimPrefix(name, "*.")) {
		return domain.Invalid("name", "a domain, like example.com or shop.localhost, or *.example.com, without http:// or a port")
	}
	return nil
}

// ValidLabels checks label keys and values.
func ValidLabels(l map[string]string) error {
	if len(l) > 32 {
		return domain.Invalid("labels", "at most 32 labels")
	}
	for k, v := range l {
		if !labelKeyRe.MatchString(k) || len(v) > 63 || !labelValRe.MatchString(v) {
			return domain.Invalid("labels", fmt.Sprintf("label %q: keys and values use letters, digits, '-', '_' and '.' (up to 63)", k))
		}
	}
	return nil
}

var (
	labelKeyRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._/-]{0,61}[A-Za-z0-9])?$`)
	labelValRe = regexp.MustCompile(`^([A-Za-z0-9]([A-Za-z0-9._-]{0,61}[A-Za-z0-9])?)?$`)
)
