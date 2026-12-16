package native

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// dialClient is an HTTP client whose connections go through the step's
// Dial, so a host that names one of the workspace's applications reaches it
// on the private network ("http://voice:8000").
func dialClient(c nodes.Context, timeout time.Duration) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) { return c.Dial(ctx, addr) }
	return &http.Client{Timeout: timeout, Transport: tr}
}

func speechNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "media.speech", DisplayName: "Text to speech", Category: "ai", Icon: "audio-lines", Risk: nodes.RiskWrite,
		Description: "Turns a text into spoken audio with a speech service and keeps the WAV file in a volume.",
		Credentials: []string{"httpBearer", "httpHeader"},
		Params: []nodes.ParamSpec{
			{Name: "text", Label: "Text", Type: nodes.TString, Required: true, Multiline: true, Default: "{{ $json.text }}"},
			{Name: "engine", Label: "Speech service", Type: nodes.TOptions, Default: "openai", NoExpr: true, Options: []nodes.Option{
				{Value: "openai", Label: "Speech API (/audio/speech)"}, {Value: "elevenlabs", Label: "ElevenLabs"}},
				Description: "The /audio/speech form is spoken by many services, including ones you run yourself as an application."},
			{Name: "url", Label: "Service address", Type: nodes.TString, Placeholder: "http://voice:8000/v1",
				Description: "Address up to /v1. The name of one of the workspace's applications works as the host. Empty uses the hosted service (api.openai.com or api.elevenlabs.io)."},
			{Name: "voice", Label: "Voice", Type: nodes.TString, Placeholder: "alloy"},
			{Name: "model", Label: "Model", Type: nodes.TString, Description: "Empty uses the service's default."},
			{Name: "speed", Label: "Speed", Type: nodes.TNumber, Default: 1, Description: "1 is normal."},
			{Name: "options", Label: "More options", Type: nodes.TKeyValue,
				Description: "Extra fields the service accepts, sent as they are (numbers and true/false are converted)."},
			{Name: "volume", Label: "Volume", Type: nodes.TString, Required: true, Placeholder: "media", Description: "Created when it does not exist."},
			{Name: "path", Label: "File path in the volume", Type: nodes.TString, Placeholder: "audio/intro.wav",
				Description: "Empty names it after the execution and the item."},
			{Name: "field", Label: "Output field", Type: nodes.TString, Default: "audio", NoExpr: true},
			concurrencyParam(),
		},
		AgentHints: `Writes a WAV file to the volume and adds {"volume","path","fileName","mimeType","size","duration"} (duration in seconds) under "field" (default "audio") to each item; the audio itself never enters the items. ` +
			`engine "openai" posts {model, input, voice, speed, response_format:"wav", ...options} to <url>/audio/speech: OpenAI, or a speech server run as an application of the workspace (url "http://<application>:<port>/v1"). ` +
			`engine "elevenlabs" speaks ElevenLabs' text-to-speech form (needs a voice id): the hosted service with a Header auth connection (name xi-api-key), or a compatible server at "url" (its address up to /v1). Keep one text per item (a sentence or a scene) so each gets its own file and duration, e.g. for media.video scenes.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		credType, cred, err := c.Credential()
		if err != nil {
			return nil, err
		}
		engine, _ := c.String("engine", 0)
		field, _ := c.String("field", 0)
		if field == "" {
			field = "audio"
		}
		client := dialClient(c, 15*time.Minute)
		out, err := perItem(c, intParam(c, "concurrency", 1), func(i int, it domain.Item) ([]domain.Item, error) {
			text, _ := c.String("text", i)
			if strings.TrimSpace(text) == "" {
				return nil, errors.New("the text to speak is empty")
			}
			voice, _ := c.String("voice", i)
			model, _ := c.String("model", i)
			speed, _ := c.Number("speed", i)
			opts := speechOptions(c, "options", i)
			volume, _ := c.String("volume", i)
			p, _ := c.String("path", i)
			if strings.TrimSpace(p) == "" {
				p = fmt.Sprintf("speech/%s-%d.wav", c.ExecutionID(), i)
			}
			var wav []byte
			switch engine {
			case "elevenlabs":
				base, _ := c.String("url", i)
				wav, err = elevenLabsSpeech(c.Ctx(), client, base, credType, cred, text, voice, model, speed, opts)
			default:
				base, _ := c.String("url", i)
				wav, err = openAISpeech(c.Ctx(), client, base, credType, cred, text, voice, model, speed, opts)
			}
			if err != nil {
				return nil, err
			}
			dur, err := wavDuration(wav)
			if err != nil {
				return nil, fmt.Errorf("the speech service did not answer with WAV audio: %w", err)
			}
			ref, err := writeVolumeFile(c, volume, p, wav, "audio/wav")
			if err != nil {
				return nil, err
			}
			ref["duration"] = dur
			res := domain.Item{}
			for k, v := range it {
				res[k] = v
			}
			res[field] = ref
			return []domain.Item{res}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

// speechOptions reads a key/value parameter, turning numbers and booleans
// into JSON values.
func speechOptions(c nodes.Context, name string, i int) map[string]any {
	out := map[string]any{}
	v, _ := c.Param(name, i)
	list, _ := v.([]any)
	for _, e := range list {
		m, _ := e.(map[string]any)
		k := strings.TrimSpace(fmt.Sprint(m["name"]))
		if k == "" || m["name"] == nil {
			continue
		}
		out[k] = jsonValue(m["value"])
	}
	return out
}

func jsonValue(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	s = strings.TrimSpace(s)
	if s == "true" || s == "false" {
		return s == "true"
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return s
}

func authHeaders(req *http.Request, credType string, cred map[string]any) {
	switch credType {
	case "httpBearer":
		if t, _ := cred["token"].(string); t != "" {
			req.Header.Set("Authorization", "Bearer "+t)
		}
	case "httpHeader":
		n, _ := cred["name"].(string)
		v, _ := cred["value"].(string)
		if n != "" {
			req.Header.Set(n, v)
		}
	}
}

func postAudio(ctx context.Context, client *http.Client, u string, body map[string]any, credType string, cred map[string]any) ([]byte, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	authHeaders(req, credType, cred)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, mediaMaxBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("speech service answered %d: %s", resp.StatusCode, truncate(string(data), 300))
	}
	return data, nil
}

func openAISpeech(ctx context.Context, client *http.Client, base, credType string, cred map[string]any, text, voice, model string, speed float64, opts map[string]any) ([]byte, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	if _, err := url.Parse(base); err != nil {
		return nil, fmt.Errorf("service address: %w", err)
	}
	body := map[string]any{"input": text, "response_format": "wav"}
	if voice != "" {
		body["voice"] = voice
	}
	if model != "" {
		body["model"] = model
	}
	if speed > 0 && speed != 1 {
		body["speed"] = speed
	}
	for k, v := range opts {
		body[k] = v
	}
	return postAudio(ctx, client, base+"/audio/speech", body, credType, cred)
}

// elevenLabsBase is ElevenLabs' API; a variable so tests can point it at a fake.
var elevenLabsBase = "https://api.elevenlabs.io/v1"

func elevenLabsSpeech(ctx context.Context, client *http.Client, base, credType string, cred map[string]any, text, voice, model string, speed float64, opts map[string]any) ([]byte, error) {
	if voice == "" {
		return nil, errors.New("set the voice id")
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = elevenLabsBase
		if credType == "" {
			return nil, errors.New("ElevenLabs needs a Header auth connection (name xi-api-key)")
		}
	}
	body := map[string]any{"text": text}
	if model != "" {
		body["model_id"] = model
	}
	if speed > 0 && speed != 1 {
		body["voice_settings"] = map[string]any{"speed": speed}
	}
	for k, v := range opts {
		body[k] = v
	}
	const rate = 24000
	pcm, err := postAudio(ctx, client, base+"/text-to-speech/"+url.PathEscape(voice)+"?output_format=pcm_"+strconv.Itoa(rate), body, credType, cred)
	if err != nil {
		return nil, err
	}
	return pcmToWAV(pcm, rate, 1, 16), nil
}

// pcmToWAV wraps raw little-endian PCM samples in a WAV header.
func pcmToWAV(pcm []byte, rate, channels, bits int) []byte {
	var b bytes.Buffer
	block := channels * bits / 8
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+len(pcm)))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(channels), uint32(rate), uint32(rate * block), uint16(block), uint16(bits)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(pcm)))
	b.Write(pcm)
	return b.Bytes()
}

// wavDuration reads a WAV file's length in seconds. A streamed file whose
// data size is unknown (0 or 0xFFFFFFFF) is measured by its bytes.
func wavDuration(b []byte) (float64, error) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return 0, errors.New("not a WAV file")
	}
	var byteRate uint32
	for off := 12; off+8 <= len(b); {
		id := string(b[off : off+4])
		size := binary.LittleEndian.Uint32(b[off+4 : off+8])
		body := off + 8
		switch id {
		case "fmt ":
			if body+12 > len(b) {
				return 0, errors.New("short WAV header")
			}
			byteRate = binary.LittleEndian.Uint32(b[body+8 : body+12])
		case "data":
			if byteRate == 0 {
				return 0, errors.New("WAV data before its format")
			}
			n := int64(size)
			if rest := int64(len(b) - body); size == 0 || size == 0xFFFFFFFF || n > rest {
				n = rest
			}
			return float64(n) / float64(byteRate), nil
		}
		next := int64(body) + int64(size) + int64(size&1)
		if next > int64(len(b)) {
			break
		}
		off = int(next)
	}
	return 0, errors.New("WAV file without audio data")
}
