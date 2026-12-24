package resource

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/domain"
)

// Template is a ready structure for a container (template: postgres): it
// fills in the fields its author would otherwise look up. It only fills in:
// what it wrote is in the container from then on, to be read and changed
// there, and a template that changes later changes no container. Templates
// are files outside the binary (the folder templates/), in the signed list
// the official modules come in.
type Template struct {
	Name  string `json:"template" yaml:"template"`
	Title string `json:"title" yaml:"title"`
	Help  string `json:"help" yaml:"help"`
	// Brand is the logo shown beside it.
	Brand string `json:"brand,omitempty" yaml:"brand"`
	// Versions are tags of the image known to work, the usual one first.
	Versions []string `json:"versions,omitempty" yaml:"versions"`
	// With is what it asks for: which container is its database.
	With map[string]Ask `json:"with,omitempty" yaml:"with"`
	// Secret lists the keys made for it, in a secret named after the
	// container.
	Secret []string `json:"secret,omitempty" yaml:"secret"`
	// Container is the fields it fills in. ${name} is the container's name,
	// ${name_} the same with _ for -, and ${database.host} (port, user,
	// database, secret, key) what the container given for database says.
	Container map[string]any `json:"container" yaml:"container"`
}

// Ask is one thing a template asks for: a container that signs in one of
// these ways.
type Ask struct {
	Help  string   `json:"help" yaml:"help"`
	Login []string `json:"login" yaml:"login"`
}

// Login says how to open what a container runs.
type Login = domain.Login

// LoginTypes are the ways in a container can declare.
var LoginTypes = []string{"postgres", "mysql", "redis", "mongodb"}

// Reached is a container as another one's template sees it.
type Reached struct {
	Host string
	Port int
	Login
}

// ParseTemplate reads and checks a template file.
func ParseTemplate(file []byte) (Template, error) {
	var t Template
	d := yaml.NewDecoder(bytes.NewReader(file))
	d.KnownFields(true)
	if err := d.Decode(&t); err != nil {
		return t, fmt.Errorf("template: %w", err)
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return t, errors.New("template: one file holds one template")
	}
	if err := ValidName(t.Name); err != nil {
		return t, fmt.Errorf("template: %w", err)
	}
	if t.Title == "" || t.Help == "" {
		return t, fmt.Errorf("template %s: write its title and its help", t.Name)
	}
	// JSON's shapes, as the fields of any resource have.
	b, err := json.Marshal(t.Container)
	if err == nil {
		t.Container = nil
		err = json.Unmarshal(b, &t.Container)
	}
	if err != nil {
		return t, fmt.Errorf("template %s: %w", t.Name, err)
	}
	for _, f := range []string{"template", "with", "diskMb", "publish"} {
		if _, ok := t.Container[f]; ok {
			return t, fmt.Errorf("template %s: %s is for the person who uses it to say", t.Name, f)
		}
	}
	// Filled in for a container that has all it asks for, it is a valid one.
	with := map[string]Reached{}
	for name, ask := range t.With {
		if len(ask.Login) == 0 || ask.Help == "" {
			return t, fmt.Errorf("template %s: with.%s says what it is (help) and how it signs in (login)", t.Name, name)
		}
		with[name] = Reached{Host: "other", Port: 1234, Login: Login{Type: ask.Login[0], User: "u", Database: "d", Secret: "s", Key: "k"}}
	}
	spec, err := t.Fill("name", with)
	if err != nil {
		return t, err
	}
	var cs ContainerSpec
	if err := DecodeSpec(Object{Kind: "container", Name: "name", Spec: spec}, &cs); err != nil {
		return t, fmt.Errorf("template %s: %w", t.Name, err)
	}
	if cs.Image == "" {
		return t, fmt.Errorf("template %s: container.image is missing", t.Name)
	}
	if err := checkLogin(cs.Login); err != nil {
		return t, fmt.Errorf("template %s: %w", t.Name, err)
	}
	return t, nil
}

func checkLogin(l *Login) error {
	switch {
	case l == nil:
		return nil
	case !slices.Contains(LoginTypes, l.Type):
		return fmt.Errorf("login: type is one of %s", strings.Join(LoginTypes, ", "))
	case (l.Secret == "") != (l.Key == ""):
		return errors.New("login: write the secret and its key together")
	}
	return nil
}

var blank = regexp.MustCompile(`\$\{([a-z_.]+)\}`)

// Fill answers the container's fields for a container of this name.
func (t Template) Fill(name string, with map[string]Reached) (map[string]any, error) {
	for _, ask := range slices.Sorted(maps.Keys(t.With)) {
		r, ok := with[ask]
		if !ok {
			return nil, fmt.Errorf("the template %s asks for %s (%s): write with: {%s: NAME}", t.Name, ask, t.With[ask].Help, ask)
		}
		if !slices.Contains(t.With[ask].Login, r.Type) {
			return nil, fmt.Errorf("the template %s asks for %s of the type %s, and %q is of the type %s", t.Name, ask, strings.Join(t.With[ask].Login, " or "), r.Host, r.Type)
		}
	}
	for _, given := range slices.Sorted(maps.Keys(with)) {
		if _, ok := t.With[given]; !ok {
			return nil, fmt.Errorf("the template %s does not ask for %s", t.Name, given)
		}
	}
	var bad error
	word := func(m string) string {
		key := m[2 : len(m)-1]
		switch key {
		case "name":
			return name
		case "name_":
			return strings.ReplaceAll(name, "-", "_")
		}
		of, field, _ := strings.Cut(key, ".")
		if r, ok := with[of]; ok {
			switch field {
			case "host":
				return r.Host
			case "port":
				return fmt.Sprint(r.Port)
			case "user":
				return r.User
			case "database":
				return r.Database
			case "secret":
				return r.Secret
			case "key":
				return r.Key
			}
		}
		bad = fmt.Errorf("template %s: there is no %s to fill in", t.Name, m)
		return m
	}
	var walk func(v any) any
	walk = func(v any) any {
		switch v := v.(type) {
		case string:
			return blank.ReplaceAllStringFunc(v, word)
		case []any:
			out := make([]any, len(v))
			for i, x := range v {
				out[i] = walk(x)
			}
			return out
		case map[string]any:
			out := make(map[string]any, len(v))
			for k, x := range v {
				out[k] = walk(x)
			}
			return out
		}
		return v
	}
	out, _ := walk(t.Container).(map[string]any)
	return out, bad
}

// Connection is the fields of a connection of the login's type.
func (r Reached) Connection(password string) map[string]any {
	host, port := r.Host, fmt.Sprint(r.Port)
	switch r.Type {
	case "mongodb":
		u := url.URL{Scheme: "mongodb", Host: net.JoinHostPort(host, port), Path: "/"}
		if r.User != "" {
			u.User = url.UserPassword(r.User, password)
			u.RawQuery = "authSource=admin"
		}
		return map[string]any{"uri": u.String(), "database": r.Database}
	case "redis":
		return map[string]any{"host": host, "port": port, "username": r.User, "password": password, "database": r.Database}
	}
	// The way to it is the server's own network: no TLS.
	return map[string]any{"host": host, "port": port, "user": r.User, "password": password, "database": r.Database, "insecure": true}
}
