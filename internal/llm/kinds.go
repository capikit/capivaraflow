package llm

import (
	"os/exec"
	"os/user"
	"strconv"
	"strings"
)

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
	// SignIn is, for CLI providers, the command that signs Binary in, typed on
	// this server.
	SignIn string `json:"signIn,omitempty"`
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
			k.Installed, k.SignIn = &ok, SignIn(k.Kind)
		}
		out[i] = k
	}
	return out
}

// signIns sign each CLI in. Antigravity keeps the sign-in in its state
// folder on a server without a keyring, so it needs the one its runs use
// (stateDir), under the home of the user they run as.
var signIns = map[string]string{
	"codex":       "codex login",
	"claudecode":  "claude",
	"antigravity": "agy --gemini_dir ~/.cache/capivaraflow/antigravity login",
	"opencode":    "opencode auth login",
}

// SignIn is the command that signs a CLI in for capivaraflow, typed on its
// server: the sign-in belongs to the user capivaraflow runs as, and nobody
// opens a terminal as the user of a service.
func SignIn(kind string) string {
	u, err := user.Current()
	if err != nil {
		return signIns[kind]
	}
	return signInAs(kind, u)
}

// notInstalled is the error of a CLI this server does not have.
func notInstalled(name, kind string) string {
	return name + " not found: install it on the server and sign in there with `" + SignIn(kind) + "`"
}

func signInAs(kind string, u *user.User) string {
	cmd := signIns[kind]
	id, err := strconv.Atoi(u.Uid)
	if cmd == "" || err != nil || id == 0 || id >= firstPerson {
		return cmd
	}
	if strings.Contains(cmd, "~") { // the home of that user, not of who types it
		cmd = "sh -c '" + cmd + "'"
	}
	return "sudo -u " + u.Username + " -H " + cmd
}

// firstPerson is the lowest id of a person's account on Linux; below it are
// root and the users of services.
const firstPerson = 1000
