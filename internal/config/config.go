// Package config loads runtime configuration with viper. Values come from,
// in order of precedence: command-line flags, LLMFLOW_* environment
// variables, a YAML config file (llmflow.yaml) and the defaults below.
package config

import (
	"llmflow/internal/script"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// Config holds every runtime setting of the application.
type Config struct {
	Address string
	Port    string
	DataDir string

	DBDriver string // sqlite | postgres | mysql
	DBDSN    string
	// MasterKeyFile names a file with the master key; the key itself is never
	// part of the configuration.
	MasterKeyFile string

	Workers       int
	SecureCookies bool
	LogFormat     string // text | json
	LogLevel      string

	ExecTimeout       time.Duration
	ExecRetentionDays int
	AllowLocalShell   bool
	AllowPython       bool   // Code node may run Python (local interpreter, not sandboxed)
	PythonBin         string // interpreter used by the Code node
	AllowDocker       bool   // infrastructure nodes may use the Docker daemon
	DockerHost        string // unix:///var/run/docker.sock or tcp://host:2375
	// ContainerEngine runs llmflow's own containers (Code languages,
	// container nodes, services): auto | builtin | docker | off.
	ContainerEngine string
	// CodeRuntimes adds or overrides languages of the Code block (run in containers).
	CodeRuntimes    []script.Runtime
	CodeRuntimesErr error // set when code_runtimes could not be read
	AllowedEnvVars  []string
	AutoMigrate     bool
	DefaultLLMModel string
	AnthropicAPIKey string
	OpenAIAPIKey    string
	OpenAIBaseURL   string
	OllamaBaseURL   string
	NvidiaAPIKey    string

	// UpdateCheck looks up new releases on GitHub (twice a day).
	UpdateCheck bool
	// UpdateRepository is the GitHub repository releases come from.
	UpdateRepository string
	// UpdateRequestFile, set by the systemd installer, is where the app asks the
	// root updater for a version; without it the app only reports updates.
	UpdateRequestFile string
	// UpdateAPIURL and UpdateDownloadURL point at GitHub by default; a mirror or
	// GitHub Enterprise serving the same paths can stand in.
	UpdateAPIURL      string
	UpdateDownloadURL string

	// File is the config file that was read, if any.
	File string
}

// Defaults lists every key with its default value. Nested keys map to
// environment variables with "." replaced by "_" (db.dsn -> LLMFLOW_DB_DSN).
var defaults = map[string]any{
	"address":               "127.0.0.1",
	"port":                  "7731",
	"data_dir":              "data",
	"db.driver":             "sqlite",
	"db.dsn":                "",
	"workers":               8,
	"secure_cookies":        false,
	"log.format":            "text",
	"log.level":             "info",
	"exec.timeout":          "30m",
	"exec.retention_days":   30,
	"allow_local_shell":     false,
	"allow_python":          false,
	"python_bin":            "python3",
	"allow_docker":          false,
	"docker_host":           "unix:///var/run/docker.sock",
	"container_engine":      "auto",
	"allowed_env":           []string{},
	"auto_migrate":          true,
	"llm.default_model":     "",
	"llm.anthropic_api_key": "",
	"llm.openai_api_key":    "",
	"llm.openai_base_url":   "https://api.openai.com/v1",
	"llm.ollama_base_url":   "",
	"llm.nvidia_api_key":    "",
	"update.check":          true,
	"update.repository":     "iagobragadasilva/llmflow",
	"update.request_file":   "",
	"update.api_url":        "https://api.github.com",
	"update.download_url":   "https://github.com",
}

// New creates a viper instance with defaults and environment binding.
// Flags are bound to it by the commands; ReadFile adds the config file.
func New() *viper.Viper {
	v := viper.New()
	for k, d := range defaults {
		v.SetDefault(k, d)
	}
	v.SetEnvPrefix("LLMFLOW")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	// Conventional provider variables work too.
	_ = v.BindEnv("llm.anthropic_api_key", "LLMFLOW_LLM_ANTHROPIC_API_KEY", "ANTHROPIC_API_KEY")
	_ = v.BindEnv("llm.openai_api_key", "LLMFLOW_LLM_OPENAI_API_KEY", "OPENAI_API_KEY")
	_ = v.BindEnv("llm.openai_base_url", "LLMFLOW_LLM_OPENAI_BASE_URL", "OPENAI_BASE_URL")
	_ = v.BindEnv("llm.ollama_base_url", "LLMFLOW_LLM_OLLAMA_BASE_URL", "OLLAMA_BASE_URL")
	_ = v.BindEnv("llm.nvidia_api_key", "LLMFLOW_LLM_NVIDIA_API_KEY", "NVIDIA_API_KEY")
	_ = v.BindEnv("llm.default_model", "LLMFLOW_LLM_DEFAULT_MODEL", "LLMFLOW_DEFAULT_MODEL")
	return v
}

// ReadFile loads configFile, or searches for llmflow.yaml in the current
// directory, the user config directory and /etc/llmflow. A missing file is
// only an error when it was named explicitly.
func ReadFile(v *viper.Viper, configFile string) error {
	if configFile == "" {
		// Look for the file by its full name: viper's own search also accepts a
		// file called just "llmflow", which is the binary itself when it is run
		// from its own folder (./llmflow serve).
		dirs := []string{"."}
		if dir, err := os.UserConfigDir(); err == nil {
			dirs = append(dirs, filepath.Join(dir, "llmflow"))
		}
		dirs = append(dirs, "/etc/llmflow")
	search:
		for _, d := range dirs {
			for _, name := range []string{"llmflow.yaml", "llmflow.yml"} {
				if st, err := os.Stat(filepath.Join(d, name)); err == nil && st.Mode().IsRegular() {
					configFile = filepath.Join(d, name)
					break search
				}
			}
		}
		if configFile == "" {
			return nil
		}
	}
	v.SetConfigFile(configFile)
	return v.ReadInConfig()
}

// BindServeFlags registers the flags of the serve command and binds them.
func BindServeFlags(v *viper.Viper, fs *pflag.FlagSet) {
	fs.String("address", "127.0.0.1", "address to listen on")
	fs.String("port", "7731", "port to listen on")
	fs.String("data-dir", "data", "directory for the SQLite database and files")
	fs.Int("workers", 8, "number of workflow worker goroutines")
	fs.Bool("allow-python", false, "let Code nodes run Python with the local interpreter (not sandboxed)")
	fs.Bool("allow-docker", false, "let workflows manage containers through the Docker daemon (root-equivalent access)")
	fs.String("container-engine", "auto", "engine for llmflow's containers: auto (built-in when the kernel allows it), builtin, docker or off")
	fs.String("master-key-file", "", "file holding the master key (default: $LLMFLOW_MASTER_KEY or $LLMFLOW_MASTER_KEY_FILE)")
	_ = v.BindPFlag("address", fs.Lookup("address"))
	_ = v.BindPFlag("port", fs.Lookup("port"))
	_ = v.BindPFlag("data_dir", fs.Lookup("data-dir"))
	_ = v.BindPFlag("workers", fs.Lookup("workers"))
	_ = v.BindPFlag("master_key_file", fs.Lookup("master-key-file"))
	_ = v.BindPFlag("allow_python", fs.Lookup("allow-python"))
	_ = v.BindPFlag("allow_docker", fs.Lookup("allow-docker"))
	_ = v.BindPFlag("container_engine", fs.Lookup("container-engine"))
}

// BindDBFlags registers database flags shared by every command.
func BindDBFlags(v *viper.Viper, fs *pflag.FlagSet) {
	fs.String("db-driver", "sqlite", "database driver: sqlite, postgres or mysql")
	fs.String("db-dsn", "", "database connection string (default: SQLite file in the data dir)")
	_ = v.BindPFlag("db.driver", fs.Lookup("db-driver"))
	_ = v.BindPFlag("db.dsn", fs.Lookup("db-dsn"))
}

// Load builds the Config from a viper instance.
func Load(v *viper.Viper) *Config {
	cfg := &Config{
		Address:           v.GetString("address"),
		UpdateCheck:       v.GetBool("update.check"),
		UpdateRepository:  v.GetString("update.repository"),
		UpdateRequestFile: v.GetString("update.request_file"),
		UpdateAPIURL:      strings.TrimRight(v.GetString("update.api_url"), "/"),
		UpdateDownloadURL: strings.TrimRight(v.GetString("update.download_url"), "/"),
		Port:              v.GetString("port"),
		DataDir:           v.GetString("data_dir"),
		MasterKeyFile:     v.GetString("master_key_file"),
		DBDriver:          strings.ToLower(v.GetString("db.driver")),
		DBDSN:             v.GetString("db.dsn"),
		Workers:           v.GetInt("workers"),
		SecureCookies:     v.GetBool("secure_cookies"),
		LogFormat:         v.GetString("log.format"),
		LogLevel:          v.GetString("log.level"),
		ExecTimeout:       v.GetDuration("exec.timeout"),
		ExecRetentionDays: v.GetInt("exec.retention_days"),
		AllowLocalShell:   v.GetBool("allow_local_shell"),
		AllowPython:       v.GetBool("allow_python"),
		PythonBin:         v.GetString("python_bin"),
		AllowDocker:       v.GetBool("allow_docker"),
		DockerHost:        v.GetString("docker_host"),
		ContainerEngine:   v.GetString("container_engine"),
		AutoMigrate:       v.GetBool("auto_migrate"),
		DefaultLLMModel:   v.GetString("llm.default_model"),
		AnthropicAPIKey:   v.GetString("llm.anthropic_api_key"),
		OpenAIAPIKey:      v.GetString("llm.openai_api_key"),
		OpenAIBaseURL:     v.GetString("llm.openai_base_url"),
		OllamaBaseURL:     strings.TrimRight(v.GetString("llm.ollama_base_url"), "/"),
		NvidiaAPIKey:      v.GetString("llm.nvidia_api_key"),
		File:              v.ConfigFileUsed(),
	}
	if err := v.UnmarshalKey("code_runtimes", &cfg.CodeRuntimes); err != nil {
		cfg.CodeRuntimesErr = err
	}
	// allowed_env accepts a YAML list or a comma-separated env value.
	for _, s := range v.GetStringSlice("allowed_env") {
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				cfg.AllowedEnvVars = append(cfg.AllowedEnvVars, p)
			}
		}
	}
	if cfg.Workers <= 0 {
		cfg.Workers = 8
	}
	if cfg.ExecTimeout <= 0 {
		cfg.ExecTimeout = 30 * time.Minute
	}
	if cfg.ExecRetentionDays <= 0 {
		cfg.ExecRetentionDays = 30
	}
	if cfg.DBDSN == "" && cfg.DBDriver == "sqlite" {
		cfg.DBDSN = "file:" + filepath.Join(cfg.DataDir, "llmflow.db") +
			"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)"
	}
	return cfg
}
