package llm

import "os/exec"

// Access says how capivaraflow reaches a provider's models.
const (
	// AccessAPI providers are official HTTP APIs: an API key (or a local
	// server address) is all they need.
	AccessAPI = "api"
	// AccessCLI providers drive a coding tool installed on the server (its
	// own login, plan and agent loop); capivaraflow only adapts it.
	AccessCLI = "cli"
)

// KindInfo describes a provider kind for the settings screen and validation.
type KindInfo struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Access    string `json:"access"`
	Key       string `json:"key"`     // required | optional | none
	BaseURL   string `json:"baseUrl"` // required | optional | none
	ModelHint string `json:"modelHint,omitempty"`
	// Binary is the program a CLI provider runs (its base URL overrides it).
	Binary string `json:"binary,omitempty"`
	// Installed reports, for CLI providers, whether Binary is on this server.
	Installed *bool `json:"installed,omitempty"`
}

// Kinds lists the provider kinds capivaraflow supports, official APIs first.
var Kinds = []KindInfo{
	{Kind: "anthropic", Name: "Claude (Anthropic)", Access: AccessAPI, Key: "required", BaseURL: "none", ModelHint: "claude-opus-5-5"},
	{Kind: "openai", Name: "OpenAI", Access: AccessAPI, Key: "required", BaseURL: "none"},
	{Kind: "nvidia", Name: "NVIDIA", Access: AccessAPI, Key: "required", BaseURL: "none", ModelHint: "meta/llama-3.3-70b-instruct"},
	{Kind: "groq", Name: "Groq", Access: AccessAPI, Key: "required", BaseURL: "none"},
	{Kind: "gemini", Name: "Gemini (Google AI Studio)", Access: AccessAPI, Key: "required", BaseURL: "none"},
	{Kind: "cerebras", Name: "Cerebras", Access: AccessAPI, Key: "required", BaseURL: "none"},
	{Kind: "openrouter", Name: "OpenRouter", Access: AccessAPI, Key: "required", BaseURL: "none"},
	{Kind: "ollama", Name: "Ollama", Access: AccessAPI, Key: "none", BaseURL: "optional", ModelHint: "llama3.3"},
	{Kind: "openai_compat", Name: "OpenAI-compatible", Access: AccessAPI, Key: "optional", BaseURL: "required"},
	{Kind: "codex", Name: "ChatGPT (Codex CLI)", Access: AccessCLI, Key: "none", BaseURL: "none", Binary: "codex"},
	{Kind: "claudecode", Name: "Claude Code (CLI)", Access: AccessCLI, Key: "none", BaseURL: "none", Binary: "claude", ModelHint: "sonnet"},
	{Kind: "antigravity", Name: "Antigravity (CLI)", Access: AccessCLI, Key: "none", BaseURL: "none", Binary: "agy", ModelHint: "gemini-4-hydrogen-medium"},
	{Kind: "opencode", Name: "OpenCode", Access: AccessCLI, Key: "none", BaseURL: "none", Binary: "opencode", ModelHint: "anthropic/claude-sonnet-5-5"},
}

// hostedURLs are the hosted services that speak OpenAI's chat API at a
// fixed address: a key is all they need. Each lists many unrelated models,
// answers several calls at once and knows nothing of local-server extras.
var hostedURLs = map[string]string{
	"openai":     "https://api.openai.com/v1",
	"nvidia":     NvidiaBaseURL,
	"groq":       "https://api.groq.com/openai/v1",
	"gemini":     "https://generativelanguage.googleapis.com/v1beta/openai",
	"cerebras":   "https://api.cerebras.ai/v1",
	"openrouter": "https://openrouter.ai/api/v1",
}

// Hosted tells whether a kind is one of the hosted OpenAI-style services.
func Hosted(kind string) bool {
	_, ok := hostedURLs[kind]
	return ok
}

// Kind returns the description of a provider kind.
func Kind(kind string) (KindInfo, bool) {
	for _, k := range Kinds {
		if k.Kind == kind {
			return k, true
		}
	}
	return KindInfo{}, false
}

// AccessOf returns how a provider kind is reached ("" when unknown).
func AccessOf(kind string) string {
	k, _ := Kind(kind)
	return k.Access
}

// CLIInstalled reports whether the program behind a CLI provider is on this
// server; bin overrides the kind's default program.
func CLIInstalled(kind, bin string) bool {
	k, ok := Kind(kind)
	if !ok || k.Access != AccessCLI {
		return false
	}
	if bin == "" {
		bin = k.Binary
	}
	_, err := exec.LookPath(bin)
	return err == nil
}

// KindsWithStatus returns Kinds with Installed filled in for CLI providers.
func KindsWithStatus() []KindInfo {
	out := make([]KindInfo, len(Kinds))
	for i, k := range Kinds {
		if k.Access == AccessCLI {
			ok := CLIInstalled(k.Kind, "")
			k.Installed = &ok
		}
		out[i] = k
	}
	return out
}
