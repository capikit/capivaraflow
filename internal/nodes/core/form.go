package core

import (
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/sheet"
)

// extraTriggers are the triggers that bring outside things in: hosted forms
// and news feeds (with the feed reader step).
func extraTriggers() []nodes.Node {
	return []nodes.Node{formTrigger(), feedTrigger(), feedNode()}
}

// FormFieldTypes are the kinds of field a hosted form can ask for.
var FormFieldTypes = []string{"text", "email", "number", "textarea", "select", "checkbox", "date"}

func formTrigger() nodes.Node {
	types := make([]nodes.Option, 0, len(FormFieldTypes))
	labels := map[string]string{"text": "Short text", "email": "E-mail", "number": "Number", "textarea": "Long text",
		"select": "Choice from a list", "checkbox": "Checkbox", "date": "Date"}
	for _, t := range FormFieldTypes {
		types = append(types, nodes.Option{Value: t, Label: labels[t]})
	}
	return define(nodes.Descriptor{
		Type: "trigger.form", DisplayName: "On form sent", Category: "trigger", Icon: "clipboard-list", Kind: nodes.KindTrigger,
		Description: "Publishes a form page at /form/<path>; every submission starts the workflow with the answers.",
		Params: []nodes.ParamSpec{
			{Name: "path", Label: "Path", Type: nodes.TString, Required: true, Placeholder: "contact", NoExpr: true,
				Description: "The form is served at /form/<path> (published and active) and /form-test/<path> (draft)."},
			{Name: "title", Label: "Title", Type: nodes.TString, Placeholder: "Contact us", NoExpr: true},
			{Name: "description", Label: "Description", Type: nodes.TString, Multiline: true, NoExpr: true},
			{Name: "fields", Label: "Fields", Type: nodes.TCollection, NoExpr: true, Fields: []nodes.ParamSpec{
				{Name: "label", Label: "Label", Type: nodes.TString, NoExpr: true},
				{Name: "name", Label: "Field name", Type: nodes.TString, NoExpr: true, Description: "Key in the output item; empty: derived from the label."},
				{Name: "type", Label: "Type", Type: nodes.TOptions, Default: "text", NoExpr: true, Options: types},
				{Name: "options", Label: "Choices (one per line)", Type: nodes.TString, Multiline: true, NoExpr: true,
					ShowIf: map[string][]string{"type": {"select"}}},
				{Name: "placeholder", Label: "Placeholder", Type: nodes.TString, NoExpr: true},
				{Name: "required", Label: "Required", Type: nodes.TBoolean, Default: false, NoExpr: true},
			}},
			{Name: "submitLabel", Advanced: true, Label: "Button text", Type: nodes.TString, Default: "Send", NoExpr: true},
			{Name: "afterSubmit", Advanced: true, Label: "After sending", Type: nodes.TOptions, Default: "message", NoExpr: true, Options: []nodes.Option{
				{Value: "message", Label: "Show a message"}, {Value: "redirect", Label: "Go to an address"}}},
			{Name: "message", Advanced: true, Label: "Message", Type: nodes.TString, Default: "Thank you! Your answer was sent.", Multiline: true, NoExpr: true,
				ShowIf: map[string][]string{"afterSubmit": {"message"}}},
			{Name: "redirectUrl", Advanced: true, Label: "Address", Type: nodes.TString, Placeholder: "https://example.com/thanks", NoExpr: true,
				ShowIf: map[string][]string{"afterSubmit": {"redirect"}}},
		},
		AgentHints: `Hosted form page, public, at /form/<path> (published + active workflow) or /form-test/<path> (draft, for testing). ` +
			`Output item: one key per field name with the answer (numbers as numbers, checkboxes as true/false, dates as "YYYY-MM-DD") plus ` +
			`"submittedAt" (ISO). Example params: {"path":"contact","title":"Contact us","fields":[{"label":"Name","name":"name","type":"text","required":true},` +
			`{"label":"E-mail","name":"email","type":"email","required":true},{"label":"Topic","name":"topic","type":"select","options":["Sales","Support"]},` +
			`{"label":"Message","name":"message","type":"textarea"}],"message":"Thanks, we will answer soon."}. Field types: text, email, number, textarea, select, checkbox, date.`,
	}, passTrigger)
}

// FormField is one question of a hosted form.
type FormField struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	Options     []string `json:"options,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
}

// Form is a hosted form as its visitors see it.
type Form struct {
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Fields      []FormField `json:"fields"`
	SubmitLabel string      `json:"submitLabel"`
	AfterSubmit string      `json:"afterSubmit"`
	Message     string      `json:"message"`
	RedirectURL string      `json:"redirectUrl,omitempty"`
}

var nonWord = regexp.MustCompile(`[^a-zA-Z0-9_]+`)

// FieldKey derives an output key from a field label ("E-mail address" →
// "e_mail_address").
func FieldKey(label string) string {
	k := strings.Trim(nonWord.ReplaceAllString(strings.ToLower(strings.TrimSpace(label)), "_"), "_")
	if k == "" {
		return "field"
	}
	return k
}

// Choices reads the answers a field offers: a list, or text with one per
// line (a single line may separate them with commas). \n written as two
// characters, as models do, is a line break too: no answer has one.
func Choices(v any) []string {
	raw, _ := v.(string)
	if list, ok := v.([]any); ok {
		var parts []string
		for _, o := range list {
			parts = append(parts, fmt.Sprint(o))
		}
		raw = strings.Join(parts, "\n")
	}
	raw = strings.TrimSpace(strings.ReplaceAll(raw, `\n`, "\n"))
	sep := "\n"
	if _, list := v.([]any); !list && !strings.Contains(raw, "\n") {
		sep = ","
	}
	var out []string
	for _, o := range strings.Split(raw, sep) {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}

func str(p map[string]any, k, def string) string {
	if v, ok := p[k].(string); ok && strings.TrimSpace(v) != "" {
		return v
	}
	return def
}

// FormFrom reads a trigger.form step's parameters.
func FormFrom(p map[string]any) Form {
	f := Form{Title: str(p, "title", ""), Description: str(p, "description", ""), SubmitLabel: str(p, "submitLabel", "Send"),
		AfterSubmit: str(p, "afterSubmit", "message"), Message: str(p, "message", "Thank you! Your answer was sent."),
		RedirectURL: str(p, "redirectUrl", ""), Fields: []FormField{}}
	list, _ := p["fields"].([]any)
	seen := map[string]bool{}
	for _, raw := range list {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		ff := FormField{Label: str(m, "label", ""), Name: strings.TrimSpace(str(m, "name", "")), Type: str(m, "type", "text"),
			Placeholder: str(m, "placeholder", ""), Required: nodes.Truthy(m["required"])}
		if ff.Label == "" && ff.Name == "" {
			continue
		}
		if ff.Name == "" {
			ff.Name = FieldKey(ff.Label)
		}
		if ff.Label == "" {
			ff.Label = ff.Name
		}
		for base, i := ff.Name, 2; seen[ff.Name]; i++ {
			ff.Name = fmt.Sprintf("%s_%d", base, i)
		}
		seen[ff.Name] = true
		valid := false
		for _, t := range FormFieldTypes {
			valid = valid || t == ff.Type
		}
		if !valid {
			ff.Type = "text"
		}
		if ff.Type == "select" {
			ff.Options = Choices(m["options"])
		}
		f.Fields = append(f.Fields, ff)
	}
	return f
}

// Check validates answers against the form. It returns the item that
// starts the workflow, or the problems by field name.
func (f Form) Check(values map[string]any) (domain.Item, map[string]string) {
	item := domain.Item{}
	problems := map[string]string{}
	for _, ff := range f.Fields {
		raw := values[ff.Name]
		s := strings.TrimSpace(fmt.Sprint(raw))
		if raw == nil {
			s = ""
		}
		if len(s) > 10000 {
			problems[ff.Name] = "too long"
			continue
		}
		if ff.Type == "checkbox" {
			item[ff.Name] = nodes.Truthy(raw) && s != "off"
			if ff.Required && !item[ff.Name].(bool) {
				problems[ff.Name] = "required"
			}
			continue
		}
		if s == "" {
			if ff.Required {
				problems[ff.Name] = "required"
			}
			item[ff.Name] = nil
			if ff.Type != "number" {
				item[ff.Name] = ""
			}
			continue
		}
		switch ff.Type {
		case "email":
			if a, err := mail.ParseAddress(s); err != nil || a.Address != s {
				problems[ff.Name] = "invalid email"
				continue
			}
			item[ff.Name] = s
		case "number":
			n, ok := sheet.ParseNumber(s)
			if !ok {
				problems[ff.Name] = "not a number"
				continue
			}
			item[ff.Name] = n
		case "date":
			if _, err := time.Parse("2006-01-02", s); err != nil {
				problems[ff.Name] = "invalid date"
				continue
			}
			item[ff.Name] = s
		case "select":
			ok := false
			for _, o := range ff.Options {
				ok = ok || o == s
			}
			if !ok {
				problems[ff.Name] = "not one of the choices"
				continue
			}
			item[ff.Name] = s
		default:
			item[ff.Name] = s
		}
	}
	item["submittedAt"] = time.Now().UTC().Format(time.RFC3339)
	return item, problems
}
