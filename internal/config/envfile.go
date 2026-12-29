package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/viper"
	"go.yaml.in/yaml/v3"

	"capivaraflow/internal/crypto"
)

// EnvFileName is the file beside the configuration file with the settings
// kept out of it, above all the secrets. The installed service gets it from
// systemd (EnvironmentFile); the commands typed on the server read it here,
// so both see the same settings.
const EnvFileName = "capivaraflow.env"

// EnvFileError means the environment file is there and could not be read.
type EnvFileError struct {
	File string
	Err  error
}

func (e *EnvFileError) Error() string {
	why := e.Err.Error()
	if errors.Is(e.Err, fs.ErrPermission) {
		why = "only the server's user and root may: use sudo"
	}
	return fmt.Sprintf("cannot read %s, which holds settings too (%s)", e.File, why)
}

func (e *EnvFileError) Unwrap() error { return e.Err }

// EnvFile is the environment file that goes with configFile, or "" when there
// is none.
func EnvFile(configFile string) string {
	if configFile == "" {
		return ""
	}
	f := filepath.Join(filepath.Dir(configFile), EnvFileName)
	if _, err := os.Stat(f); errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	return f
}

// loadEnvFile puts the settings of the environment file in this process's
// environment, where v and the vault look for them. One that is already set
// wins, as it is the more explicit: the service's own (the same file, read by
// systemd) or one typed before the command.
func loadEnvFile(v *viper.Viper) error {
	file := EnvFile(v.ConfigFileUsed())
	if file == "" {
		return nil
	}
	values, err := ReadEnvFile(file)
	if err != nil {
		return err
	}
	// The master key has two names, and one of them is enough.
	if os.Getenv(crypto.EnvMasterKey) != "" || os.Getenv(crypto.EnvMasterKeyFile) != "" {
		delete(values, crypto.EnvMasterKey)
		delete(values, crypto.EnvMasterKeyFile)
	}
	for name, value := range values {
		if _, set := os.LookupEnv(name); set || !(strings.HasPrefix(name, "CAPIVARAFLOW_") || IsEnvSecret(name)) {
			continue
		}
		if err := os.Setenv(name, value); err != nil {
			return &EnvFileError{File: file, Err: err}
		}
	}
	return nil
}

// ReadEnvFile gives the variables of an environment file.
func ReadEnvFile(file string) (map[string]string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, &EnvFileError{File: file, Err: err}
	}
	values := map[string]string{}
	for _, e := range parseEnvFile(string(data)) {
		values[e.name] = e.value // the last one counts
	}
	return values, nil
}

// envEntry is one variable of an environment file.
type envEntry struct {
	line        int
	name, value string
}

// parseEnvFile reads VARIABLE=value lines the way systemd reads an
// EnvironmentFile (systemd.exec(5)): # and ; start a comment, a value may be
// in quotes and then go on over several lines, and a \ takes the character
// after it as it is. A $ is a character like any other. What is not a
// variable is left out, as systemd does.
func parseEnvFile(text string) []envEntry {
	const blank = " \t\r"
	var out []envEntry
	line, i := 1, 0
	next := func() byte {
		c := text[i]
		i++
		if c == '\n' {
			line++
		}
		return c
	}
	for i < len(text) {
		if strings.IndexByte(blank+"\n", text[i]) >= 0 {
			next()
			continue
		}
		at, end := line, strings.IndexByte(text[i:], '\n')
		if end < 0 {
			end = len(text) - i
		}
		name, _, found := strings.Cut(text[i:i+end], "=")
		if text[i] == '#' || text[i] == ';' || !found {
			i += end
			continue
		}
		i += len(name) + 1
		var value []byte
		keep := 0 // how much of value is not blanks at its end
		quote, begun := byte(0), false
	value:
		for i < len(text) {
			c := next()
			switch {
			case quote != 0 && c == quote:
				quote, begun = 0, false
				continue
			case quote == '\'':
			case quote == '"':
				if c == '\\' && i < len(text) {
					if c = next(); c == '\n' {
						continue
					}
					if strings.IndexByte("\"\\`$", c) < 0 {
						value = append(value, '\\')
					}
				}
			case c == '\n':
				break value
			case c == '\\' && i < len(text):
				begun = true
				if c = next(); c == '\n' {
					continue
				}
			case !begun && (c == '"' || c == '\''):
				quote = c
				continue
			case strings.IndexByte(blank, c) >= 0:
				if begun {
					value = append(value, c)
				}
				continue
			default:
				begun = true
			}
			value = append(value, c)
			keep = len(value)
		}
		if name = strings.TrimRight(name, blank); envName(name) {
			out = append(out, envEntry{line: at, name: name, value: string(value[:keep])})
		}
	}
	return out
}

// envName reports whether s can be the name of a variable.
func envName(s string) bool {
	for i, r := range s {
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return s != ""
}

// otherVariables are the CAPIVARAFLOW_* names that are not a setting of the
// file, and may be in the environment file all the same.
var otherVariables = []string{crypto.EnvMasterKey, "CAPIVARAFLOW_DEFAULT_MODEL", "CAPIVARAFLOW_CONFIG", "CAPIVARAFLOW_CTL_CONFIG"}

// ValidateEnv checks an environment file as Validate does the configuration
// file: settings that do not exist (with a suggestion) and wrong values.
func ValidateEnv(data []byte) []Problem {
	keys := map[string]Key{}
	for _, k := range Keys {
		keys[EnvName(k.Name)] = k
	}
	var probs []Problem
	for _, e := range parseEnvFile(string(data)) {
		k, known := keys[e.name]
		switch {
		case known && e.value != "":
			if msg, warning := checkValue(k, &yaml.Node{Kind: yaml.ScalarNode, Value: e.value}); msg != "" {
				probs = append(probs, Problem{Line: e.line, Key: e.name, Message: msg, Warning: warning})
			}
		case !known && strings.HasPrefix(e.name, "CAPIVARAFLOW_") && !slices.Contains(otherVariables, e.name):
			msg := "unknown setting"
			if s := suggest(e.name, func(k Key) string { return EnvName(k.Name) }); s != "" {
				msg += "; did you mean " + EnvName(s) + "?"
			}
			probs = append(probs, Problem{Line: e.line, Key: e.name, Message: msg, Warning: true})
		}
	}
	return probs
}
