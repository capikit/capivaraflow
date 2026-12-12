// Package config loads runtime configuration from environment variables.
package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config holds every runtime setting of the application.
type Config struct {
	Address string
	Port    string
	DataDir string

	DBDriver string // sqlite | postgres | mysql
	DBDSN    string

	EncryptionKey string // base64 32 bytes; generated in DataDir when empty
	Workers       int
	SecureCookies bool
	LogFormat     string // text | json
	LogLevel      string

	ExecTimeout      time.Duration
	AllowLocalShell  bool
	AllowedEnvVars   []string
	AutoMigrate      bool
	DefaultLLMModel  string
	AnthropicAPIKey  string
	OpenAIAPIKey     string
	OpenAIBaseURL    string
	OllamaBaseURL    string
}

// Load reads configuration from LLMFLOW_* variables with sane defaults.
func Load() *Config {
	dataDir := env("LLMFLOW_DATA_DIR", "data")
	cfg := &Config{
		Address:         env("LLMFLOW_ADDRESS", "127.0.0.1"),
		Port:            env("LLMFLOW_PORT", "7731"),
		DataDir:         dataDir,
		DBDriver:        strings.ToLower(env("LLMFLOW_DB_DRIVER", "sqlite")),
		DBDSN:           env("LLMFLOW_DB_DSN", ""),
		EncryptionKey:   env("LLMFLOW_ENCRYPTION_KEY", ""),
		Workers:         envInt("LLMFLOW_WORKERS", 8),
		SecureCookies:   envBool("LLMFLOW_SECURE_COOKIES", false),
		LogFormat:       env("LLMFLOW_LOG_FORMAT", "text"),
		LogLevel:        env("LLMFLOW_LOG_LEVEL", "info"),
		ExecTimeout:     envDuration("LLMFLOW_EXEC_TIMEOUT", 30*time.Minute),
		AllowLocalShell: envBool("LLMFLOW_ALLOW_LOCAL_SHELL", false),
		AutoMigrate:     envBool("LLMFLOW_AUTO_MIGRATE", true),
		DefaultLLMModel: env("LLMFLOW_DEFAULT_MODEL", ""),
		AnthropicAPIKey: os.Getenv("ANTHROPIC_API_KEY"),
		OpenAIAPIKey:    os.Getenv("OPENAI_API_KEY"),
		OpenAIBaseURL:   env("OPENAI_BASE_URL", "https://api.openai.com/v1"),
		OllamaBaseURL:   env("OLLAMA_BASE_URL", ""),
	}
	if v := os.Getenv("LLMFLOW_ALLOWED_ENV"); v != "" {
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); s != "" {
				cfg.AllowedEnvVars = append(cfg.AllowedEnvVars, s)
			}
		}
	}
	if cfg.DBDSN == "" && cfg.DBDriver == "sqlite" {
		cfg.DBDSN = "file:" + filepath.Join(dataDir, "llmflow.db") +
			"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)"
	}
	return cfg
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v > 0 {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	if v, err := strconv.ParseBool(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(key)); err == nil && v > 0 {
		return v
	}
	return def
}
