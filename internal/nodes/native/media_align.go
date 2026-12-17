package native

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/media/align"
	"capivaraflow/internal/nodes"
)

func alignNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "media.align", DisplayName: "Time the speech", Category: "ai", Icon: "audio-waveform", Risk: nodes.RiskRead,
		Description: "Finds when each word of a text is spoken in its audio, for captions and lip sync.",
		Params: []nodes.ParamSpec{
			{Name: "audio", Label: "Audio", Type: nodes.TString, Required: true, Default: "{{ $json.audio }}",
				Description: "A WAV file from Text to speech or a path in the volume."},
			{Name: "text", Label: "Text", Type: nodes.TString, Required: true, Multiline: true, Default: "{{ $json.text }}",
				Description: "What is said in the audio, as written."},
			{Name: "language", Label: "Spoken language", Type: nodes.TOptions, Default: "pt", Options: []nodes.Option{
				{Value: "pt", Label: "Portuguese"}, {Value: "es", Label: "Spanish"}, {Value: "en", Label: "English"}},
				Description: "How syllables and numbers are read."},
			{Name: "volume", Label: "Volume", Type: nodes.TString, Placeholder: "media", Description: "Where an audio given as a path is read from."},
			{Name: "field", Label: "Output field", Type: nodes.TString, Default: "timing", NoExpr: true},
		},
		AgentHints: `Times a spoken text against its WAV audio inside capivaraflow (no model, no download): voiced stretches are found by loudness, words are spread over them by syllables (numbers read as words), and punctuation pauses land on real silences. ` +
			`Adds {"words":[{"text","start","end"}],"duration"} (seconds, from the start of the audio) under "field" (default "timing"); the words are the text's own words, punctuation kept. ` +
			`Typical chain: media.speech (one text per item, audio in "audio") → media.align (same item: audio "{{ $json.audio }}", text "{{ $json.text }}") → media.video, whose "items" scenes read "timing" by default to time the karaoke captions, or media.animate, which uses the words for captions and lip sync. ` +
			`Accuracy is about a tenth of a second per word on clear speech; only 16-bit PCM WAV is read (what media.speech writes).`,
	}, func(c nodes.Context) (nodes.Result, error) {
		field, _ := c.String("field", 0)
		if field == "" {
			field = "timing"
		}
		out, err := perItem(c, 1, func(i int, it domain.Item) ([]domain.Item, error) {
			audio, err := c.Param("audio", i)
			if err != nil {
				return nil, err
			}
			text, err := c.String("text", i)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(text) == "" {
				return nil, errors.New("set the text that is spoken in the audio")
			}
			lang, _ := c.String("language", i)
			volume, _ := c.String("volume", i)
			if s, ok := audio.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "{") { // a reference that went through a text field
				var ref map[string]any
				if json.Unmarshal([]byte(s), &ref) == nil {
					audio = ref
				}
			}
			if s, ok := audio.(string); ok && strings.TrimSpace(volume) == "" && strings.TrimSpace(s) != "" {
				return nil, errors.New("set the volume to read the audio from, or give the audio from Text to speech")
			}
			b, _, err := readMediaFile(c, audio, volume)
			if err != nil {
				return nil, fmt.Errorf("audio: %w", err)
			}
			timing, err := alignAudio(b, text, lang)
			if err != nil {
				return nil, err
			}
			res := domain.Item{}
			for k, v := range it {
				res[k] = v
			}
			res[field] = timing
			return []domain.Item{res}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

// alignAudio times text against WAV bytes and returns the step's output:
// {"words":[{"text","start","end"}],"duration"}.
func alignAudio(wav []byte, text, lang string) (map[string]any, error) {
	pcm, rate, err := align.ReadWAV(wav)
	if err != nil {
		return nil, fmt.Errorf("audio: %w", err)
	}
	words := align.Words(pcm, rate, text, lang)
	list := make([]any, len(words))
	for k, w := range words {
		list[k] = map[string]any{"text": w.Text, "start": w.Start, "end": w.End}
	}
	dur := math.Round(float64(len(pcm))/float64(rate)*1000) / 1000
	return map[string]any{"words": list, "duration": dur}, nil
}
