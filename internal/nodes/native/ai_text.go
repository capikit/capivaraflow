package native

import (
	"errors"
	"strings"
	"unicode"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

func aiSummarize() nodes.Node {
	return define(nodes.Descriptor{
		Type: "ai.summarize", DisplayName: "AI: summarize", Category: "ai", Icon: "file-text", Risk: nodes.RiskRead,
		Description: "Has a model summarize each item's text, or all items together. Long texts are summarized in parts first.",
		Params: append([]nodes.ParamSpec{
			{Name: "scope", Label: "Summarize", Type: nodes.TOptions, Default: "each", NoExpr: true, Options: []nodes.Option{
				{Value: "each", Label: "Each item"}, {Value: "all", Label: "All items together"}}},
			{Name: "text", Label: "Text", Type: nodes.TString, Required: true, Multiline: true, Default: "{{ $json.text }}",
				Description: "With all items together, this is read from every item and joined."},
			{Name: "length", Label: "Length", Type: nodes.TOptions, Default: "medium", NoExpr: true, Options: []nodes.Option{
				{Value: "short", Label: "Short"}, {Value: "medium", Label: "Medium"}, {Value: "long", Label: "Long"}}},
			{Name: "style", Label: "Style", Type: nodes.TOptions, Default: "paragraph", NoExpr: true, Options: []nodes.Option{
				{Value: "paragraph", Label: "Paragraphs"}, {Value: "bullets", Label: "Bullet points"}}},
			{Name: "language", Label: "Language", Type: nodes.TString, NoExpr: true, Placeholder: "Portuguese",
				Description: "Empty writes in the language of the text."},
			{Name: "instructions", Label: "Extra instructions", Type: nodes.TString, Multiline: true, NoExpr: true,
				Placeholder: "Focus on decisions and deadlines."},
			{Name: "field", Advanced: true, Label: "Output field", Type: nodes.TString, Default: "summary", NoExpr: true},
			{Name: "chunkChars", Advanced: true, Label: "Part size (characters)", Type: nodes.TNumber, Default: 6000, NoExpr: true,
				Description: "Texts longer than this are summarized in parts, then the parts together. Keep it under a third of the model's context (about 4 characters per token)."},
		}, append(aiModelParams(0.2), concurrencyParam())...),
		AgentHints: `scope="each" adds "field" (default "summary") to every item. scope="all" returns one item {summary, count} built from the "text" of every item. Long input is split into parts of chunkChars characters, each part is condensed, then the notes are combined (repeated until they fit), so it works with small local models with 8k context. Options: length short|medium|long, style paragraph|bullets, language (empty = same as the text). Example: {"scope":"all","text":"{{ $json.title }}: {{ $json.body }}","length":"short","style":"bullets","language":"Portuguese"}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		call, err := newAICaller(c)
		if err != nil {
			return nil, err
		}
		s := summarizer{call: call, chunk: intParam(c, "chunkChars", 6000)}
		s.length, _ = c.String("length", 0)
		s.style, _ = c.String("style", 0)
		s.language, _ = c.String("language", 0)
		s.extra, _ = c.String("instructions", 0)
		field, _ := c.String("field", 0)
		if field == "" {
			field = "summary"
		}
		scope, _ := c.String("scope", 0)
		if scope == "all" {
			var parts []string
			in := c.Input()
			for i := range in {
				t, err := c.String("text", i)
				if err != nil {
					return nil, err
				}
				if strings.TrimSpace(t) != "" {
					parts = append(parts, strings.TrimSpace(t))
				}
			}
			sum, err := s.summarize(strings.Join(parts, "\n\n---\n\n"))
			if err != nil {
				return nil, err
			}
			return nodes.Main([]domain.Item{{field: sum, "count": len(in)}}), nil
		}
		out, err := perItem(c, intParam(c, "concurrency", 1), func(i int, it domain.Item) ([]domain.Item, error) {
			t, err := c.String("text", i)
			if err != nil {
				return nil, err
			}
			res := copyItem(it)
			res[field], err = s.summarize(t)
			return []domain.Item{res}, err
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

type summarizer struct {
	call                           *aiCaller
	chunk                          int
	length, style, language, extra string
}

// summarize condenses text with map-reduce: parts that do not fit one
// prompt are turned into notes, notes are joined and condensed again until
// they fit, then the final summary is written with the chosen options.
func (s summarizer) summarize(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", nil
	}
	chunk := max(s.chunk, 500)
	for round := 0; len([]rune(text)) > chunk; round++ {
		if round == 6 {
			text = clip(text, chunk)
			break
		}
		var notes []string
		for _, part := range splitChunks(text, chunk) {
			if strings.TrimSpace(part) == "" {
				continue
			}
			n, err := s.call.text("Condense this part of a longer text into short notes. Keep facts, names, numbers, dates and decisions. Write in the text's language. Reply with the notes only.", part)
			if err != nil {
				return "", err
			}
			notes = append(notes, n)
		}
		next := strings.Join(notes, "\n")
		if len(next) >= len(text) { // the model is not shortening: stop looping
			text = clip(next, chunk)
			break
		}
		text = next
	}
	return s.call.text(s.prompt(), text)
}

func (s summarizer) prompt() string {
	var b strings.Builder
	b.WriteString("Summarize the text")
	switch s.length {
	case "short":
		if s.style == "bullets" {
			b.WriteString(" in at most 3 bullet points")
		} else {
			b.WriteString(" in one or two sentences")
		}
	case "long":
		if s.style == "bullets" {
			b.WriteString(" in up to 12 bullet points")
		} else {
			b.WriteString(" in a few paragraphs")
		}
	default:
		if s.style == "bullets" {
			b.WriteString(" in 4 to 7 bullet points")
		} else {
			b.WriteString(" in one paragraph")
		}
	}
	if s.style == "bullets" {
		b.WriteString(` starting with "- "`)
	}
	b.WriteString(".")
	if s.language != "" {
		b.WriteString(" Write in " + s.language + ".")
	} else {
		b.WriteString(" Write in the text's language.")
	}
	if s.extra != "" {
		b.WriteString(" " + strings.TrimSpace(s.extra))
	}
	b.WriteString(" Reply with the summary only.")
	return b.String()
}

func aiTranslate() nodes.Node {
	return define(nodes.Descriptor{
		Type: "ai.translate", DisplayName: "AI: translate", Category: "ai", Icon: "pen-line", Risk: nodes.RiskRead,
		Description: "Has a model translate each item's text into another language, keeping its formatting.",
		Params: append([]nodes.ParamSpec{
			{Name: "text", Label: "Text", Type: nodes.TString, Required: true, Multiline: true, Default: "{{ $json.text }}"},
			{Name: "target", Label: "Into", Type: nodes.TString, Required: true, Placeholder: "English",
				Description: "The language to translate into, such as English, Brazilian Portuguese or es."},
			{Name: "source", Label: "From", Type: nodes.TString, Description: "Empty lets the model detect it."},
			{Name: "keepFormat", Advanced: true, Label: "Keep formatting", Type: nodes.TBoolean, Default: true, NoExpr: true,
				Description: "Keeps line breaks, Markdown, HTML tags, placeholders, code and links as they are."},
			{Name: "instructions", Label: "Extra instructions", Type: nodes.TString, Multiline: true, NoExpr: true,
				Placeholder: "Use an informal tone. Do not translate product names."},
			{Name: "field", Advanced: true, Label: "Output field", Type: nodes.TString, Default: "translation", NoExpr: true},
			{Name: "chunkChars", Advanced: true, Label: "Part size (characters)", Type: nodes.TNumber, Default: 4000, NoExpr: true,
				Description: "Longer texts are translated in parts and joined, so they fit small context windows."},
		}, append(aiModelParams(0.2), concurrencyParam())...),
		AgentHints: `Adds "field" (default "translation") to each item. "target" is required (a language name). Long texts are translated in parts of chunkChars characters, cut at paragraph or sentence boundaries, and joined back with the original line breaks. Example: {"text":"{{ $json.body }}","target":"English","keepFormat":true}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		call, err := newAICaller(c)
		if err != nil {
			return nil, err
		}
		keep, _ := c.Bool("keepFormat", 0)
		extra, _ := c.String("instructions", 0)
		field, _ := c.String("field", 0)
		if field == "" {
			field = "translation"
		}
		chunk := max(intParam(c, "chunkChars", 4000), 200)
		out, err := perItem(c, intParam(c, "concurrency", 1), func(i int, it domain.Item) ([]domain.Item, error) {
			text, err := c.String("text", i)
			if err != nil {
				return nil, err
			}
			target, _ := c.String("target", i)
			source, _ := c.String("source", i)
			if strings.TrimSpace(target) == "" {
				return nil, errors.New("set the language to translate into")
			}
			system := translatePrompt(target, source, extra, keep)
			var b strings.Builder
			for _, part := range splitChunks(text, chunk) {
				core := strings.TrimSpace(part)
				if core == "" {
					b.WriteString(part)
					continue
				}
				tr, err := call.text(system, core)
				if err != nil {
					return nil, err
				}
				// Keep the whitespace around each part, so paragraphs stay apart.
				lead := part[:len(part)-len(strings.TrimLeftFunc(part, unicode.IsSpace))]
				trail := part[len(strings.TrimRightFunc(part, unicode.IsSpace)):]
				b.WriteString(lead + unwrapFence(tr, core) + trail)
			}
			res := copyItem(it)
			res[field] = b.String()
			return []domain.Item{res}, nil
		})
		if err != nil {
			return nil, err
		}
		return nodes.Main(out), nil
	})
}

func translatePrompt(target, source, extra string, keep bool) string {
	var b strings.Builder
	b.WriteString("Translate the text")
	if source != "" {
		b.WriteString(" from " + source)
	}
	b.WriteString(" into " + target + ".")
	if keep {
		b.WriteString(" Keep the formatting exactly: line breaks, Markdown, HTML tags, placeholders like {name} or {{ x }}, code, URLs and e-mail addresses stay as they are.")
	}
	if extra != "" {
		b.WriteString(" " + strings.TrimSpace(extra))
	}
	b.WriteString(" Reply with the translation only, without notes.")
	return b.String()
}

// unwrapFence removes a code fence the model put around its whole answer
// when the source had none.
func unwrapFence(out, source string) string {
	if strings.HasPrefix(source, "```") || !strings.HasPrefix(out, "```") || !strings.HasSuffix(out, "```") {
		return out
	}
	inner := strings.TrimSuffix(out, "```")
	if i := strings.Index(inner, "\n"); i >= 0 {
		inner = inner[i+1:]
	}
	return strings.TrimSpace(inner)
}
