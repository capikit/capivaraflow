package manifest

import (
	"fmt"

	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/domain"
)

// Configuration in application and job files: env values may come from a
// connection, and files are written into the containers.
//
//	env:
//	  MODE: production
//	  DB_PASSWORD: { secret: main-db, key: password }
//	files:
//	  - path: /etc/app/config.yaml
//	    content: |
//	      level: info
//	  - { path: db-password, secret: main-db, key: password }   # /run/secrets/db-password

// EnvValue is a variable's value, or the connection field it comes from.
type EnvValue struct {
	Value  string
	Secret string
	Key    string
}

// UnmarshalYAML accepts a scalar or {secret, key}.
func (e *EnvValue) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag != "!!null" {
			e.Value = n.Value
		}
		return nil
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if v.Kind != yaml.ScalarNode {
				return fmt.Errorf("line %d: %s must be text", v.Line, k.Value)
			}
			switch k.Value {
			case "secret":
				e.Secret = v.Value
			case "key":
				e.Key = v.Value
			default:
				return fmt.Errorf("line %d: unknown field %q in a value from a connection (use secret and key)", k.Line, k.Value)
			}
		}
		if e.Secret == "" || e.Key == "" {
			return fmt.Errorf("line %d: a value from a connection needs secret (the connection's name) and key (its field)", n.Line)
		}
		return nil
	}
	return fmt.Errorf("line %d: an env value is text or { secret: NAME, key: FIELD }", n.Line)
}

// MarshalYAML writes the short form back.
func (e EnvValue) MarshalYAML() (any, error) {
	if e.Secret != "" {
		return struct {
			Secret string `yaml:"secret"`
			Key    string `yaml:"key"`
		}{e.Secret, e.Key}, nil
	}
	return e.Value, nil
}

// File is a file written into the containers.
type File struct {
	Path    string `yaml:"path"`
	Content string `yaml:"content,omitempty"`
	Secret  string `yaml:"secret,omitempty"`
	Key     string `yaml:"key,omitempty"`
	Mode    string `yaml:"mode,omitempty"`
}

// envIn splits a file's env into plain values and values from connections.
func envIn(in map[string]EnvValue) (map[string]string, map[string]domain.SecretRef) {
	var env map[string]string
	var refs map[string]domain.SecretRef
	for k, v := range in {
		if v.Secret != "" {
			if refs == nil {
				refs = map[string]domain.SecretRef{}
			}
			refs[k] = domain.SecretRef{Secret: v.Secret, Key: v.Key}
			continue
		}
		if env == nil {
			env = map[string]string{}
		}
		env[k] = v.Value
	}
	return env, refs
}

func envOut(env map[string]string, refs map[string]domain.SecretRef) map[string]EnvValue {
	if len(env) == 0 && len(refs) == 0 {
		return nil
	}
	out := map[string]EnvValue{}
	for k, v := range env {
		out[k] = EnvValue{Value: v}
	}
	for k, r := range refs {
		out[k] = EnvValue{Secret: r.Secret, Key: r.Key}
	}
	return out
}

func filesIn(fs []File) []domain.ConfigFile {
	var out []domain.ConfigFile
	for _, f := range fs {
		out = append(out, domain.ConfigFile{Path: f.Path, Content: f.Content, Secret: f.Secret, Key: f.Key, Mode: f.Mode})
	}
	return out
}

func filesOut(fs []domain.ConfigFile) []File {
	var out []File
	for _, f := range fs {
		out = append(out, File{Path: f.Path, Content: f.Content, Secret: f.Secret, Key: f.Key, Mode: f.Mode})
	}
	return out
}
