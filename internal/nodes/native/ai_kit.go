package native

// Shared helpers of the AI steps (classify, extract, sentiment, summarize,
// translate, agent). They are written for small local models as much as for
// large hosted ones: short prompts, a JSON schema the server can enforce as a
// grammar, tolerant parsing of answers and one corrective retry.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"capivaraflow/internal/nodes"
)

// aiModelParams are the model settings every AI step shares with ai.llm.
func aiModelParams(defaultTemp any) []nodes.ParamSpec {
	return []nodes.ParamSpec{
		{Name: "provider", Label: "Provider", Type: nodes.TString, NoExpr: true, Description: "Empty uses the workspace default."},
		{Name: "model", Label: "Model", Type: nodes.TString, NoExpr: true, Description: "Empty uses the provider default. Several, separated by commas, are tried in order while one is busy."},
		{Name: "temperature", Advanced: true, Label: "Temperature", Type: nodes.TNumber, NoExpr: true, Default: defaultTemp,
			Description: "0 gives the most repeatable answers; higher values vary more. Empty keeps the provider's default."},
	}
}

// aiCaller sends the requests of one AI step.
type aiCaller struct {
	c        nodes.Context
	llm      nodes.LLM
	provider string
	model    string
	temp     *float64
}

func newAICaller(c nodes.Context) (*aiCaller, error) {
	llm := c.LLM()
	if llm == nil {
		return nil, errors.New("no AI provider is configured: add one in Settings → Workspace → AI providers")
	}
	a := &aiCaller{c: c, llm: llm}
	a.provider, _ = c.String("provider", 0)
	a.model, _ = c.String("model", 0)
	if v := c.Raw("temperature"); v != nil && v != "" {
		if t, err := c.Number("temperature", 0); err == nil && t >= 0 {
			a.temp = &t
		}
	}
	return a, nil
}

func (a *aiCaller) request(system, prompt string) nodes.CompleteRequest {
	return nodes.CompleteRequest{WorkspaceID: a.c.WorkspaceID(), ProviderID: a.provider, Model: a.model,
		System: system, Prompt: prompt, Temperature: a.temp}
}

// text asks for a plain-text answer.
func (a *aiCaller) text(system, prompt string) (string, error) {
	out, err := a.llm.Complete(a.c.Ctx(), a.request(system, prompt))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(stripThinking(out)), nil
}

// checkFunc validates a parsed answer (v is nil when the text held no JSON;
// raw is the model's text). final is true on the last attempt, where a check
// may accept a partial answer instead of failing.
type checkFunc func(v any, raw string, final bool) (any, error)

// json asks for a JSON object matching schema, parses it leniently and lets
// check validate it. A wrong answer is retried once, telling the model what
// was wrong.
func (a *aiCaller) json(system, prompt string, schema map[string]any, check checkFunc) (any, error) {
	req := a.request(system, prompt)
	req.JSON, req.Schema = true, schema
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			req.Prompt = prompt + "\n\nYour previous answer was not valid (" + truncate(lastErr.Error(), 200) +
				"). Reply again with only the JSON object."
		}
		raw, err := a.llm.Complete(a.c.Ctx(), req)
		if err != nil {
			return nil, err
		}
		v, _ := parseLooseJSON(raw)
		out, err := check(v, raw, attempt == 1)
		if err == nil {
			return out, nil
		}
		lastErr = err
		if a.c.Ctx().Err() != nil {
			return nil, a.c.Ctx().Err()
		}
	}
	return nil, fmt.Errorf("the model's answer was not usable after a retry: %w", lastErr)
}

var thinkRe = regexp.MustCompile(`(?s)<think>.*?</think>`)

// stripThinking drops reasoning that some local servers leave in the text.
func stripThinking(s string) string {
	s = thinkRe.ReplaceAllString(s, "")
	if i := strings.Index(s, "</think>"); i >= 0 { // the opening tag was in the prompt template
		s = s[i+len("</think>"):]
	}
	return s
}

var trailingComma = regexp.MustCompile(`,\s*([}\]])`)

// parseLooseJSON finds a JSON value in a model's answer: it drops reasoning
// and code fences, takes the first balanced object or array and forgives
// trailing commas, which small models often add.
func parseLooseJSON(s string) (any, error) {
	s = strings.TrimSpace(stripThinking(s))
	var v any
	if err := json.Unmarshal([]byte(s), &v); err == nil {
		return v, nil
	}
	cand := balanced(s)
	if cand == "" {
		return nil, errors.New("no JSON object in the answer")
	}
	if err := json.Unmarshal([]byte(cand), &v); err == nil {
		return v, nil
	}
	if err := json.Unmarshal([]byte(trailingComma.ReplaceAllString(cand, "$1")), &v); err == nil {
		return v, nil
	}
	return nil, errors.New("the answer is not valid JSON")
}

// balanced returns the first {...} or [...] block of s, matching brackets
// outside strings.
func balanced(s string) string {
	start := strings.IndexAny(s, "{[")
	for start >= 0 {
		depth, inStr, esc := 0, false, false
		for i := start; i < len(s); i++ {
			ch := s[i]
			switch {
			case esc:
				esc = false
			case inStr && ch == '\\':
				esc = true
			case ch == '"':
				inStr = !inStr
			case inStr:
			case ch == '{' || ch == '[':
				depth++
			case ch == '}' || ch == ']':
				depth--
				if depth == 0 {
					return s[start : i+1]
				}
			}
		}
		next := strings.IndexAny(s[start+1:], "{[")
		if next < 0 {
			return ""
		}
		start += next + 1
	}
	return ""
}

// clip shortens text to max characters so a prompt fits small context
// windows (about 4 characters per token).
func clip(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + " …"
}

// splitChunks cuts text into pieces of at most max characters, preferring
// paragraph, line and sentence boundaries. Joining the pieces gives the text
// back exactly, so translations keep the original layout.
func splitChunks(text string, max int) []string {
	if max <= 0 || utf8.RuneCountInString(text) <= max {
		return []string{text}
	}
	var out []string
	rest := text
	for utf8.RuneCountInString(rest) > max {
		r := []rune(rest)
		window := string(r[:max])
		cut := -1
		for _, sep := range []string{"\n\n", "\n", ". ", "! ", "? ", "; ", ", ", " "} {
			if i := strings.LastIndex(window, sep); i > len(window)/3 {
				cut = i + len(sep)
				break
			}
		}
		if cut <= 0 {
			cut = len(window)
		}
		out = append(out, rest[:cut])
		rest = rest[cut:]
	}
	if rest != "" {
		out = append(out, rest)
	}
	return out
}

// normName compares category names loosely: case, spaces, quotes and
// punctuation around them do not matter.
func normName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return strings.Join(strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(s)), " ")
}

// mentions returns the indexes of names that appear as whole words in text.
func mentions(text string, names []string) []int {
	low := " " + strings.ToLower(text) + " "
	var out []int
	for i, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" {
			continue
		}
		re, err := regexp.Compile(`(^|[^\pL\pN])` + regexp.QuoteMeta(n) + `([^\pL\pN]|$)`)
		if err == nil && re.MatchString(low) {
			out = append(out, i)
		}
	}
	return out
}

// copyItem returns a shallow copy of an item.
func copyItem(it map[string]any) map[string]any {
	out := make(map[string]any, len(it)+1)
	for k, v := range it {
		out[k] = v
	}
	return out
}
