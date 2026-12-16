package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"capivaraflow/internal/nodes"
)

// NvidiaGenAIURL is where NVIDIA's hosted API serves its picture models.
// A variable so tests can point it at a fake server.
var NvidiaGenAIURL = "https://ai.api.nvidia.com/v1/genai"

// DefaultPictureModel is the picture model used per provider kind when the
// step names none.
func DefaultPictureModel(kind string) string {
	switch kind {
	case "nvidia":
		return "black-forest-labs/flux.2-klein-4b"
	case "openai":
		return "gpt-image-1"
	}
	return ""
}

// Picture implements nodes.Pictures with the workspace's AI providers.
func (m *Manager) Picture(ctx context.Context, req nodes.PictureRequest) (nodes.Picture, error) {
	p, _, err := m.Get(ctx, req.WorkspaceID, req.ProviderID)
	if err != nil {
		return nodes.Picture{}, err
	}
	o, ok := p.(*OpenAICompat)
	if !ok {
		return nodes.Picture{}, fmt.Errorf("provider kind %s cannot create pictures; use an NVIDIA or OpenAI-compatible provider", p.Kind())
	}
	return o.Picture(ctx, req)
}

// Picture creates one picture: NVIDIA's hosted picture models, or the
// /images/generations endpoint of OpenAI and compatible servers.
func (o *OpenAICompat) Picture(ctx context.Context, req nodes.PictureRequest) (nodes.Picture, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = DefaultPictureModel(o.kind)
	}
	if model == "" {
		return nodes.Picture{}, errors.New("set the picture model")
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return nodes.Picture{}, errors.New("the picture prompt is empty")
	}
	var (
		data []byte
		err  error
	)
	if o.kind == "nvidia" {
		data, err = o.nvidiaPicture(ctx, model, req)
	} else {
		data, err = o.openAIPicture(ctx, model, req)
	}
	if err != nil {
		return nodes.Picture{}, err
	}
	return nodes.Picture{Data: data, MimeType: http.DetectContentType(data), Model: model}, nil
}

func (o *OpenAICompat) post(ctx context.Context, u string, body any) ([]byte, error) {
	b, _ := json.Marshal(body)
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json")
	if o.apiKey != "" {
		r.Header.Set("Authorization", "Bearer "+o.apiKey)
	}
	resp, err := o.http.Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return nil, fmt.Errorf("picture request answered %d: %s", resp.StatusCode, msg)
	}
	return out, nil
}

func (o *OpenAICompat) nvidiaPicture(ctx context.Context, model string, req nodes.PictureRequest) ([]byte, error) {
	body := map[string]any{"prompt": req.Prompt}
	if req.Width > 0 && req.Height > 0 {
		body["width"], body["height"] = req.Width, req.Height
	}
	if req.Seed > 0 {
		body["seed"] = req.Seed
	}
	if req.Steps > 0 {
		body["steps"] = req.Steps
	}
	// The hosted API serves pictures apart from chat; a self-hosted
	// server (another base URL) answers at its own /v1/infer.
	u := strings.TrimRight(NvidiaGenAIURL, "/") + "/" + model
	if o.baseURL != "" && o.baseURL != NvidiaBaseURL {
		u = strings.TrimSuffix(o.baseURL, "/v1") + "/v1/infer"
	}
	out, err := o.post(ctx, u, body)
	if err != nil {
		return nil, err
	}
	var r struct {
		Artifacts []struct {
			Base64       string `json:"base64"`
			FinishReason string `json:"finishReason"`
		} `json:"artifacts"`
		Image string `json:"image"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("picture answer: %w", err)
	}
	b64 := r.Image
	if len(r.Artifacts) > 0 {
		if fr := r.Artifacts[0].FinishReason; fr != "" && fr != "SUCCESS" {
			return nil, fmt.Errorf("the picture was not made: %s", strings.ToLower(fr))
		}
		b64 = r.Artifacts[0].Base64
	}
	if b64 == "" {
		return nil, errors.New("the picture answer had no picture")
	}
	return base64.StdEncoding.DecodeString(b64)
}

func (o *OpenAICompat) openAIPicture(ctx context.Context, model string, req nodes.PictureRequest) ([]byte, error) {
	body := map[string]any{"model": model, "prompt": req.Prompt, "n": 1}
	if req.Width > 0 && req.Height > 0 {
		body["size"] = fmt.Sprintf("%dx%d", req.Width, req.Height)
	}
	if strings.HasPrefix(model, "dall-e") {
		body["response_format"] = "b64_json"
	}
	out, err := o.post(ctx, o.baseURL+"/images/generations", body)
	if err != nil {
		return nil, err
	}
	var r struct {
		Data []struct {
			B64 string `json:"b64_json"`
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("picture answer: %w", err)
	}
	if len(r.Data) == 0 {
		return nil, errors.New("the picture answer had no picture")
	}
	if r.Data[0].B64 != "" {
		return base64.StdEncoding.DecodeString(r.Data[0].B64)
	}
	if r.Data[0].URL == "" {
		return nil, errors.New("the picture answer had no picture")
	}
	g, err := http.NewRequestWithContext(ctx, http.MethodGet, r.Data[0].URL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := o.http.Do(g)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("downloading the picture answered %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}
