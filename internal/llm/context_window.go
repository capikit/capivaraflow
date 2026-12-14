package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ContextSizer is implemented by providers that can tell how many tokens a
// model accepts per request. Callers that build large prompts (the
// assistant) use it to shrink what they send to small local models.
type ContextSizer interface {
	// ContextWindow returns the model's context size in tokens, or 0 when
	// unknown (cloud APIs, servers that do not say).
	ContextWindow(ctx context.Context, model string) int
}

type ctxEntry struct {
	n  int
	at time.Time
}

var ctxCache sync.Map // baseURL|model -> ctxEntry

// ContextWindow asks self-hosted servers for the model's context size:
// llama.cpp answers /props with the size it was started with, Ollama answers
// /api/show with the model's num_ctx (its default is small when unset). Cloud
// APIs return 0. Answers are cached for ten minutes.
func (o *OpenAICompat) ContextWindow(ctx context.Context, model string) int {
	if o.kind == "openai" || o.kind == "nvidia" {
		return 0
	}
	if model == "" {
		model = o.defaultModel
	}
	key := o.baseURL + "|" + model
	if v, ok := ctxCache.Load(key); ok && time.Since(v.(ctxEntry).at) < 10*time.Minute {
		return v.(ctxEntry).n
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	root := strings.TrimSuffix(o.baseURL, "/v1")
	n := o.llamaCppContext(ctx, root, model)
	if n == 0 && o.kind == "ollama" {
		n = o.ollamaContext(ctx, root, model)
	}
	ctxCache.Store(key, ctxEntry{n: n, at: time.Now()})
	return n
}

func (o *OpenAICompat) getJSON(ctx context.Context, method, u string, body any, out any) bool {
	var req *http.Request
	var err error
	if body != nil {
		b, _ := json.Marshal(body)
		req, err = http.NewRequestWithContext(ctx, method, u, strings.NewReader(string(b)))
	} else {
		req, err = http.NewRequestWithContext(ctx, method, u, nil)
	}
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	if o.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+o.apiKey)
	}
	resp, err := o.http.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out) == nil
}

func (o *OpenAICompat) llamaCppContext(ctx context.Context, root, model string) int {
	var props struct {
		Settings struct {
			NCtx int `json:"n_ctx"`
		} `json:"default_generation_settings"`
	}
	u := root + "/props"
	if model != "" {
		// A llama.cpp router answers for the model it would load.
		u += "?model=" + url.QueryEscape(model)
	}
	if o.getJSON(ctx, http.MethodGet, u, nil, &props) {
		return props.Settings.NCtx
	}
	return 0
}

func (o *OpenAICompat) ollamaContext(ctx context.Context, root, model string) int {
	var show struct {
		Parameters string `json:"parameters"`
	}
	if !o.getJSON(ctx, http.MethodPost, root+"/api/show", map[string]any{"model": model}, &show) {
		return 0
	}
	for _, line := range strings.Split(show.Parameters, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "num_ctx" {
			if n, err := strconv.Atoi(f[1]); err == nil {
				return n
			}
		}
	}
	// Ollama serves requests with a small window unless the model sets one.
	return 4096
}
