package native

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// category is one choice of the classify and sentiment steps.
type category struct{ name, description string }

// classifyOptions configures the shared classify logic.
type classifyOptions struct {
	task      string // first line of the system prompt
	multiple  bool
	other     bool // the model may answer "other" (sent to fallback)
	score     bool
	scoreHelp string
	field     string
	extra     string // the user's own instructions
	maxChars  int
}

func aiClassify() nodes.Node {
	return define(nodes.Descriptor{
		Type: "ai.classify", DisplayName: "AI: sort into categories", Category: "ai", Icon: "split", Risk: nodes.RiskRead,
		Description:    "Has a model put each item's text into one of your categories and sends it out of that category's output.",
		DynamicOutputs: &nodes.DynamicOutputs{Param: "categories", LabelKey: "name", Fallback: true},
		Params: append([]nodes.ParamSpec{
			{Name: "text", Label: "Text", Type: nodes.TString, Required: true, Multiline: true, Default: "{{ $json.text }}",
				Description: "What to sort. Usually an expression such as {{ $json.body }}."},
			{Name: "categories", Label: "Categories", Type: nodes.TCollection, Required: true, Fields: []nodes.ParamSpec{
				{Name: "name", Label: "Name", Type: nodes.TString, NoExpr: true, Required: true},
				{Name: "description", Label: "When it applies", Type: nodes.TString, NoExpr: true},
			}, Description: "Each category gets its own output. A short description helps small models a lot."},
			{Name: "multiple", Label: "Allow several categories", Type: nodes.TBoolean, Default: false, NoExpr: true,
				Description: "Sends the item out of every category that applies."},
			{Name: "allowOther", Label: "Allow none of them", Type: nodes.TBoolean, Default: true, NoExpr: true,
				Description: "The model may say that no category fits; the item then goes out of the fallback output."},
			{Name: "instructions", Label: "Extra instructions", Type: nodes.TString, Multiline: true, NoExpr: true},
			{Name: "field", Advanced: true, Label: "Output field", Type: nodes.TString, Default: "category", NoExpr: true,
				Description: "Where the chosen category is written on the item. Empty leaves the item unchanged."},
			{Name: "score", Advanced: true, Label: "Add confidence", Type: nodes.TBoolean, Default: false, NoExpr: true,
				Description: "Adds <field>Score, from 0 to 1."},
			{Name: "maxChars", Advanced: true, Label: "Longest text (characters)", Type: nodes.TNumber, Default: 8000, NoExpr: true,
				Description: "Longer texts are cut, so the prompt fits small context windows."},
		}, append(aiModelParams(0), concurrencyParam())...),
		AgentHints: `Outputs are the category index as a string ("0", "1", ...) plus "fallback" (no category fits, empty text or an unusable answer). The item passes through unchanged plus "field" (default "category") with the category name (a list when multiple=true). Works with small local models: the answer is constrained by a JSON schema when the provider supports it and parsed leniently otherwise. Example: {"text":"{{ $json.message }}","categories":[{"name":"bug","description":"something is broken"},{"name":"question","description":"asks how to do something"},{"name":"feature","description":"asks for something new"}]}. Connect "0" to the bug branch, "1" to questions and so on.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		cats, err := categoriesParam(c, "categories", nil)
		if err != nil {
			return nil, err
		}
		multiple, _ := c.Bool("multiple", 0)
		other, _ := c.Bool("allowOther", 0)
		score, _ := c.Bool("score", 0)
		extra, _ := c.String("instructions", 0)
		field, _ := c.String("field", 0)
		return runClassify(c, cats, classifyOptions{
			task: "Classify the text into the categories below.", multiple: multiple, other: other, score: score,
			scoreHelp: "your confidence from 0 to 1", field: field, extra: extra, maxChars: intParam(c, "maxChars", 8000),
		})
	})
}

var defaultSentiments = []category{
	{"positive", "pleased, satisfied, thankful or enthusiastic"},
	{"neutral", "factual, mixed or no clear feeling"},
	{"negative", "unhappy, critical, angry or disappointed"},
}

func aiSentiment() nodes.Node {
	def := make([]any, len(defaultSentiments))
	for i, s := range defaultSentiments {
		def[i] = map[string]any{"name": s.name, "description": s.description}
	}
	return define(nodes.Descriptor{
		Type: "ai.sentiment", DisplayName: "AI: detect sentiment", Category: "ai", Icon: "split", Risk: nodes.RiskRead,
		Description:    "Has a model read the feeling of each item's text and sends it out of the matching output.",
		DynamicOutputs: &nodes.DynamicOutputs{Param: "sentiments", LabelKey: "name", Fallback: true},
		Params: append([]nodes.ParamSpec{
			{Name: "text", Label: "Text", Type: nodes.TString, Required: true, Multiline: true, Default: "{{ $json.text }}"},
			{Name: "sentiments", Label: "Sentiments", Type: nodes.TCollection, Default: def, Fields: []nodes.ParamSpec{
				{Name: "name", Label: "Name", Type: nodes.TString, NoExpr: true, Required: true},
				{Name: "description", Label: "When it applies", Type: nodes.TString, NoExpr: true},
			}, Description: "Positive, neutral and negative by default. Add your own, such as urgent or sarcastic."},
			{Name: "score", Advanced: true, Label: "Add strength", Type: nodes.TBoolean, Default: false, NoExpr: true,
				Description: "Adds <field>Score: how strong the feeling is, from 0 to 1."},
			{Name: "instructions", Label: "Extra instructions", Type: nodes.TString, Multiline: true, NoExpr: true},
			{Name: "field", Advanced: true, Label: "Output field", Type: nodes.TString, Default: "sentiment", NoExpr: true},
			{Name: "maxChars", Advanced: true, Label: "Longest text (characters)", Type: nodes.TNumber, Default: 8000, NoExpr: true},
		}, append(aiModelParams(0), concurrencyParam())...),
		AgentHints: `Outputs are the sentiment index as a string, in the order of "sentiments" (default "0" positive, "1" neutral, "2" negative), plus "fallback" for empty text or an unusable answer. Always set "sentiments" explicitly when adding the step, so its outputs exist. Adds "field" (default "sentiment") with the name and, with score=true, "<field>Score" from 0 to 1. Example: {"text":"{{ $json.review }}","sentiments":[{"name":"positive"},{"name":"neutral"},{"name":"negative"}],"score":true}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		cats, err := categoriesParam(c, "sentiments", defaultSentiments)
		if err != nil {
			return nil, err
		}
		score, _ := c.Bool("score", 0)
		extra, _ := c.String("instructions", 0)
		field, _ := c.String("field", 0)
		return runClassify(c, cats, classifyOptions{
			task: "Decide which sentiment the text expresses.", score: score,
			scoreHelp: "how strong the feeling is, from 0 to 1", field: field, extra: extra, maxChars: intParam(c, "maxChars", 8000),
		})
	})
}

// categoriesParam reads a {name, description} collection.
func categoriesParam(c nodes.Context, name string, def []category) ([]category, error) {
	list, err := collection(c, name, 0)
	if err != nil {
		return nil, err
	}
	var out []category
	seen := map[string]bool{}
	for _, m := range list {
		n := str(m["name"])
		if n == "" {
			continue
		}
		if seen[normName(n)] {
			return nil, fmt.Errorf("%s: %q appears twice", name, n)
		}
		seen[normName(n)] = true
		out = append(out, category{n, str(m["description"])})
	}
	if len(out) == 0 {
		if def != nil {
			return def, nil
		}
		return nil, fmt.Errorf("add at least one entry to %s", name)
	}
	return out, nil
}

// classifyPrompt is the system prompt, kept short for small context windows.
func classifyPrompt(cats []category, o classifyOptions) string {
	var b strings.Builder
	b.WriteString(o.task)
	if o.multiple {
		b.WriteString(" Choose every category that applies.")
	} else {
		b.WriteString(" Choose exactly one.")
	}
	b.WriteString("\nCategories:\n")
	for _, ct := range cats {
		b.WriteString("- " + ct.name)
		if ct.description != "" {
			b.WriteString(": " + ct.description)
		}
		b.WriteString("\n")
	}
	if o.other {
		b.WriteString("- other: none of the above\n")
	}
	if o.extra != "" {
		b.WriteString(strings.TrimSpace(o.extra) + "\n")
	}
	ex := cats[0].name
	if o.multiple {
		b.WriteString(fmt.Sprintf(`Reply with JSON only, like {"categories":[%q]}`, ex))
	} else {
		b.WriteString(fmt.Sprintf(`Reply with JSON only, like {"category":%q}`, ex))
	}
	if o.score {
		b.WriteString(` and add "score": ` + o.scoreHelp)
	}
	b.WriteString(".")
	return b.String()
}

func classifySchema(cats []category, o classifyOptions) map[string]any {
	enum := make([]any, 0, len(cats)+1)
	for _, ct := range cats {
		enum = append(enum, ct.name)
	}
	if o.other {
		enum = append(enum, "other")
	}
	props := map[string]any{}
	req := []string{}
	if o.multiple {
		props["categories"] = map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": enum}}
		req = append(req, "categories")
	} else {
		props["category"] = map[string]any{"type": "string", "enum": enum}
		req = append(req, "category")
	}
	if o.score {
		props["score"] = map[string]any{"type": "number"}
		req = append(req, "score")
	}
	return map[string]any{"type": "object", "properties": props, "required": req, "additionalProperties": false}
}

// classifyAnswer is a parsed decision: category indexes (empty means
// "other") and an optional score.
type classifyAnswer struct {
	picks []int
	score *float64
}

// parseClassify reads a model's answer. It accepts the JSON asked for, a
// bare JSON string or list, and, when no JSON came back, category names
// written in the text.
func parseClassify(v any, raw string, cats []category, o classifyOptions) (classifyAnswer, error) {
	names := make([]string, len(cats))
	index := map[string]int{}
	for i, ct := range cats {
		names[i] = ct.name
		index[normName(ct.name)] = i
	}
	var vals []any
	var ans classifyAnswer
	switch x := v.(type) {
	case map[string]any:
		for _, k := range []string{"categories", "category", "sentiment", "label", "labels", "answer"} {
			if val, ok := x[k]; ok {
				if l, ok := val.([]any); ok {
					vals = l
				} else {
					vals = []any{val}
				}
				break
			}
		}
		if s, ok := x["score"].(float64); ok {
			if s > 1 && s <= 100 { // a percentage
				s /= 100
			}
			s = min(max(s, 0), 1)
			ans.score = &s
		}
		if vals == nil && len(x) == 1 { // {"bug": true}
			for k := range x {
				vals = []any{k}
			}
		}
	case []any:
		vals = x
	case string:
		vals = []any{x}
	}
	if vals == nil {
		// No JSON: look for the category names in the text.
		found := mentions(stripThinking(raw), names)
		if len(found) == 0 {
			if o.other && len(mentions(raw, []string{"other", "none"})) > 0 {
				return ans, nil
			}
			return ans, errors.New("no category was named")
		}
		if !o.multiple && len(found) > 1 {
			return ans, errors.New("several categories were named; choose one")
		}
		ans.picks = found
		return ans, nil
	}
	seen := map[int]bool{}
	for _, val := range vals {
		n := normName(str(val))
		if i, ok := index[n]; ok {
			if !seen[i] {
				ans.picks = append(ans.picks, i)
				seen[i] = true
			}
			continue
		}
		if n == "other" || n == "none" || n == "" {
			if o.other || n == "" {
				continue
			}
		}
		return ans, fmt.Errorf("%q is not one of: %s", str(val), strings.Join(names, ", "))
	}
	if !o.multiple && len(ans.picks) > 1 {
		ans.picks = ans.picks[:1]
	}
	if len(ans.picks) == 0 && !o.other {
		return ans, errors.New("choose one of: " + strings.Join(names, ", "))
	}
	return ans, nil
}

// runClassify asks the model for each item and routes it by the answer.
func runClassify(c nodes.Context, cats []category, o classifyOptions) (nodes.Result, error) {
	call, err := newAICaller(c)
	if err != nil {
		return nil, err
	}
	system := classifyPrompt(cats, o)
	schema := classifySchema(cats, o)
	in := c.Input()
	ports := make([][]int, max(len(in), 1))
	var mu sync.Mutex
	items, err := perItem(c, intParam(c, "concurrency", 1), func(i int, it domain.Item) ([]domain.Item, error) {
		text, err := c.String("text", i)
		if err != nil {
			return nil, err
		}
		res := copyItem(it)
		var ans classifyAnswer
		if strings.TrimSpace(text) != "" {
			v, err := call.json(system, clip(text, o.maxChars), schema, func(v any, raw string, _ bool) (any, error) {
				return parseClassify(v, raw, cats, o)
			})
			if err != nil {
				if c.Ctx().Err() != nil {
					return nil, err
				}
				// One unclear answer should not stop a batch: the item goes
				// to fallback with the reason.
				c.Log("item %d: %v", i, err)
				res["aiError"] = err.Error()
			} else {
				ans = v.(classifyAnswer)
			}
		}
		if o.field != "" {
			if o.multiple {
				list := make([]any, 0, len(ans.picks))
				for _, p := range ans.picks {
					list = append(list, cats[p].name)
				}
				res[o.field] = list
			} else if len(ans.picks) > 0 {
				res[o.field] = cats[ans.picks[0]].name
			} else {
				res[o.field] = nil
			}
			if o.score {
				if ans.score != nil {
					res[o.field+"Score"] = *ans.score
				} else {
					res[o.field+"Score"] = nil
				}
			}
		}
		mu.Lock()
		ports[i] = ans.picks
		mu.Unlock()
		return []domain.Item{res}, nil
	})
	if err != nil {
		return nil, err
	}
	out := nodes.Result{"fallback": {}}
	for i := range cats {
		out[fmt.Sprint(i)] = []domain.Item{}
	}
	for i, it := range items {
		if len(ports[i]) == 0 {
			out["fallback"] = append(out["fallback"], it)
			continue
		}
		for k, p := range ports[i] {
			if k > 0 { // each output gets its own copy
				it = copyItem(it)
				if i < len(in) {
					nodes.From(c, it, in[i])
				}
			}
			out[fmt.Sprint(p)] = append(out[fmt.Sprint(p)], it)
		}
	}
	return out, nil
}
