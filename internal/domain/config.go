package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Configuration and secrets of applications and jobs, the way ConfigMaps
// and Secrets serve Kubernetes pods, reduced to what capivaraflow needs:
//
//   - an environment variable can take its value from one field of a
//     connection (SecretRef); the value is read from the vault when a
//     container starts and never stored with the application or job;
//   - small files are written into each container before it starts, with
//     their text in the definition (like ConfigMap data) or from a field of
//     a connection (a secret file, by default under /run/secrets, mode 0400).
//
// Only connection names and field names are kept, so the definitions can be
// exported, compared and audited without revealing a value.

// SecretRef points at one key of a secret, or of a config when Config is
// set, by name.
type SecretRef struct {
	Secret string `json:"secret,omitempty"` // the secret's name
	Config string `json:"config,omitempty"` // or the config's name
	Key    string `json:"key"`              // the key, e.g. password
}

// Source is "secret/NAME" or "config/NAME".
func (r SecretRef) Source() string {
	if r.Config != "" {
		return "config/" + r.Config
	}
	return "secret/" + r.Secret
}

// ConfigFile is a small file placed in each container before it starts:
// Content, or the value of a connection's field (Secret and Key).
type ConfigFile struct {
	Path    string `json:"path"`
	Content string `json:"content,omitempty"`
	Secret  string `json:"secret,omitempty"`
	Config  string `json:"config,omitempty"`
	Key     string `json:"key,omitempty"`
	// Mode is the octal permission ("0644"); empty is the default: 0644
	// for text, 0400 for a secret.
	Mode string `json:"mode,omitempty"`
}

// SecretsDir is where a secret file without a directory goes.
const SecretsDir = "/run/secrets"

const (
	maxConfigFiles = 64
	maxConfigBytes = 1 << 20 // like a ConfigMap
)

// IsSecret reports whether the file's content comes from a secret.
func (f ConfigFile) IsSecret() bool { return f.Secret != "" }

// Ref is the key the file's content comes from (Secret and Config empty
// when it has its own content).
func (f ConfigFile) Ref() SecretRef { return SecretRef{Secret: f.Secret, Config: f.Config, Key: f.Key} }

// FromKey reports whether the content comes from a secret or config.
func (f ConfigFile) FromKey() bool { return f.Secret != "" || f.Config != "" }

// FileMode is the file's permission bits.
func (f ConfigFile) FileMode() uint32 {
	if f.Mode != "" {
		if m, err := strconv.ParseUint(f.Mode, 8, 32); err == nil {
			return uint32(m)
		}
	}
	if f.IsSecret() {
		return 0o400
	}
	return 0o644
}

// normalizeConfig validates an application's or job's variables from
// connections and its files, and puts them in their canonical form.
func normalizeConfig(env map[string]string, secretEnv map[string]SecretRef, files []ConfigFile) error {
	for name, ref := range secretEnv {
		if !validEnvName(name) {
			return Invalid("env", fmt.Sprintf("%q is not a valid variable name", name))
		}
		if _, ok := env[name]; ok {
			return Invalid("env", fmt.Sprintf("%s has a value and also comes from a secret or config; keep one", name))
		}
		ref.Secret, ref.Config, ref.Key = strings.TrimSpace(ref.Secret), strings.TrimSpace(ref.Config), strings.TrimSpace(ref.Key)
		if (ref.Secret == "") == (ref.Config == "") || ref.Key == "" {
			return Invalid("env", fmt.Sprintf("%s needs a secret or a config, and a key", name))
		}
		secretEnv[name] = ref
	}
	if len(files) > maxConfigFiles {
		return Invalid("files", fmt.Sprintf("at most %d files", maxConfigFiles))
	}
	seen := map[string]bool{}
	size := 0
	for i := range files {
		f := &files[i]
		f.Secret, f.Config, f.Key, f.Path = strings.TrimSpace(f.Secret), strings.TrimSpace(f.Config), strings.TrimSpace(f.Key), strings.TrimSpace(f.Path)
		if f.Secret != "" || f.Config != "" || f.Key != "" {
			if (f.Secret == "") == (f.Config == "") || f.Key == "" {
				return Invalid("files", f.Path+": a file from a key needs a secret or a config, and the key")
			}
			if f.Content != "" {
				return Invalid("files", f.Path+": give either the text or a key, not both")
			}
			// A bare name is a secret under /run/secrets, as Docker places them.
			if f.Path != "" && !strings.Contains(f.Path, "/") {
				f.Path = SecretsDir + "/" + f.Path
			}
		}
		if !strings.HasPrefix(f.Path, "/") || path.Clean(f.Path) != f.Path || f.Path == "/" {
			return Invalid("files", fmt.Sprintf("%q: use an absolute file path in the container, like /etc/app/config.yaml", f.Path))
		}
		for _, p := range []string{"/proc", "/sys", "/dev"} {
			if f.Path == p || strings.HasPrefix(f.Path, p+"/") {
				return Invalid("files", f.Path+": files cannot go under "+p)
			}
		}
		if seen[f.Path] {
			return Invalid("files", f.Path+" is listed twice")
		}
		seen[f.Path] = true
		if f.Mode != "" {
			m, err := strconv.ParseUint(strings.TrimPrefix(f.Mode, "0o"), 8, 32)
			if err != nil || m > 0o777 {
				return Invalid("files", f.Path+": the mode is octal, like 0644 or 0400")
			}
			f.Mode = fmt.Sprintf("%04o", m)
			if (f.IsSecret() && m == 0o400) || (!f.IsSecret() && m == 0o644) {
				f.Mode = "" // the default
			}
		}
		size += len(f.Content)
	}
	// One order, so a definition compares equal however its files were listed.
	sort.SliceStable(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	if size > maxConfigBytes {
		return Invalid("files", "files hold at most 1 MB of text together; use a volume for more")
	}
	return nil
}

func validEnvName(s string) bool {
	return s != "" && !strings.ContainsAny(s, "= \t\n\x00")
}

// secretNames lists the secrets and configs a definition reads
// ("secret/db", "config/web"), sorted, once each.
func secretNames(secretEnv map[string]SecretRef, files []ConfigFile) []string {
	set := map[string]bool{}
	for _, r := range secretEnv {
		set[r.Source()] = true
	}
	for _, f := range files {
		if f.FromKey() {
			set[f.Ref().Source()] = true
		}
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func configKey(secretEnv map[string]SecretRef, files []ConfigFile) string {
	if len(secretEnv) == 0 && len(files) == 0 {
		return ""
	}
	b, _ := json.Marshal(struct {
		SecretEnv map[string]SecretRef
		Files     []ConfigFile
	}{secretEnv, files})
	return string(b)
}

// ConfigDigest fingerprints a definition's variables from secrets and
// configs, its files and the versions of what they read (versions holds an
// opaque version per "secret/NAME" or "config/NAME", never a value). It is empty without
// configuration, so definitions without any keep their containers.
func ConfigDigest(secretEnv map[string]SecretRef, files []ConfigFile, versions map[string]string) string {
	key := configKey(secretEnv, files)
	if key == "" {
		return ""
	}
	b, _ := json.Marshal(struct {
		Key      string
		Versions map[string]string
	}{key, versions})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// WithConfig folds a configuration digest into a spec hash.
func WithConfig(specHash, digest string) string {
	if digest == "" {
		return specHash
	}
	sum := sha256.Sum256([]byte(specHash + "/" + digest))
	return hex.EncodeToString(sum[:8])
}

// Secrets lists the secrets and configs the application reads
// ("secret/db", "config/web").
func (s Service) Secrets() []string { return secretNames(s.SecretEnv, s.Files) }

// Secrets lists the secrets and configs the job reads.
func (j Job) Secrets() []string { return secretNames(j.SecretEnv, j.Files) }

// Connections lists the connections the application depends on: its
// registry login. A connection in use cannot be deleted.
func (s Service) Connections() []string { return withRegistry(nil, s.Registry) }

// Connections lists the connections the job depends on, as for applications.
func (j Job) Connections() []string { return withRegistry(nil, j.Registry) }

func withRegistry(names []string, registry string) []string {
	if registry == "" || slices.Contains(names, registry) {
		return names
	}
	out := append(names, registry)
	sort.Strings(out)
	return out
}
