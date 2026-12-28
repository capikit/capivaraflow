package core

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"path"
	"strings"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

// Files travel inside items as a field holding a file object:
//
//	{"fileName": "report.csv", "mimeType": "text/csv", "size": 1234, "data": "<base64>"}
//
// Any node that sends or receives files (e-mail attachments, uploads,
// downloads) reads and writes this shape. See docs/nodes.md.

// FileMaxBytes caps the files these nodes create or read, since files
// live in memory and in execution records.
const FileMaxBytes = 25 << 20

// NewFile builds a file object.
func NewFile(name, mimeType string, data []byte) map[string]any {
	if mimeType == "" {
		mimeType = mimeFor(name, data)
	}
	return map[string]any{"fileName": name, "mimeType": mimeType, "size": len(data), "data": base64.StdEncoding.EncodeToString(data)}
}

// ReadFile returns the bytes, name and type of a file object.
func ReadFile(v any) ([]byte, string, string, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, "", "", fmt.Errorf("not a file: expected an object with fileName, mimeType and data (Base64)")
	}
	s, ok := m["data"].(string)
	if !ok {
		return nil, "", "", fmt.Errorf("the file has no data")
	}
	if strings.HasPrefix(s, "data:") { // a data URL is accepted too
		if i := strings.Index(s, ","); i > 0 {
			s = s[i+1:]
		}
	}
	b, err := decodeBase64(s)
	if err != nil {
		return nil, "", "", fmt.Errorf("file data: %w", err)
	}
	name, _ := m["fileName"].(string)
	mt, _ := m["mimeType"].(string)
	return b, name, mt, nil
}

func mimeFor(name string, data []byte) string {
	if t := mime.TypeByExtension(strings.ToLower(path.Ext(name))); t != "" {
		return t
	}
	return http.DetectContentType(data)
}

var fileFormats = map[string]struct{ ext, mime string }{
	"text": {".txt", "text/plain; charset=utf-8"},
	"json": {".json", "application/json"},
	"csv":  {".csv", "text/csv; charset=utf-8"},
	"html": {".html", "text/html; charset=utf-8"},
	"xml":  {".xml", "application/xml"},
	"md":   {".md", "text/markdown; charset=utf-8"},
}

func fileMake() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.fileMake", DisplayName: "Make a file", Category: "data", Icon: "file-plus", Kind: nodes.KindAction,
		Description: "Turns text, JSON or rows into a file that steps like e-mail can attach.",
		Params: []nodes.ParamSpec{
			{Name: "format", Label: "File type", Type: nodes.TOptions, Default: "text", NoExpr: true, Options: []nodes.Option{
				{Value: "text", Label: "Text"}, {Value: "json", Label: "JSON"}, {Value: "csv", Label: "CSV (spreadsheet)"},
				{Value: "html", Label: "HTML page"}, {Value: "xml", Label: "XML"}, {Value: "md", Label: "Markdown"}}},
			{Name: "scope", Label: "Files", Type: nodes.TOptions, Default: "each", NoExpr: true, Options: []nodes.Option{
				{Value: "each", Label: "One file per item"}, {Value: "all", Label: "One file with all items"}}},
			{Name: "field", Label: "Content field", Type: nodes.TString, NoExpr: true, Placeholder: "text",
				Description: "Dot path of the content. Empty: the whole item (JSON and CSV) or nothing."},
			{Name: "fileName", Label: "File name", Type: nodes.TString, Placeholder: "report-{{ $json.id }}.csv",
				Description: "Empty: file plus the type's extension."},
			{Name: "mimeType", Advanced: true, Label: "Content type", Type: nodes.TString, NoExpr: true, Placeholder: "automatic"},
			{Name: "pretty", Advanced: true, Label: "Indent", Type: nodes.TBoolean, Default: true, NoExpr: true, ShowIf: map[string][]string{"format": {"json"}}},
			{Name: "delimiter", Advanced: true, Label: "Separator", Type: nodes.TString, NoExpr: true, ShowIf: map[string][]string{"format": {"csv"}}, Description: csvDelimiterHelp},
			{Name: "columns", Advanced: true, Label: "Columns", Type: nodes.TString, NoExpr: true, ShowIf: map[string][]string{"format": {"csv"}}, Placeholder: "name, email",
				Description: "Empty: every field, sorted by name."},
			{Name: "output", Advanced: true, Label: "File field", Type: nodes.TString, Default: "file", NoExpr: true},
		},
		AgentHints: `A file is a field holding {"fileName","mimeType","size","data"} with data in Base64. ` +
			`CSV of all items: {"format":"csv","scope":"all","fileName":"orders.csv"} outputs one item {"file":{...}}. ` +
			`Text per item: {"format":"text","field":"body","fileName":"{{ $json.id }}.txt"}. ` +
			`A text field that is already a list of rows (CSV) or an object (JSON) is used as is. Files up to 25 MB.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		format := rawString(c, "format")
		f, ok := fileFormats[format]
		if !ok {
			return nil, fmt.Errorf("unknown file type %q", format)
		}
		field := rawString(c, "field")
		out := rawString(c, "output")
		if out == "" {
			out = "file"
		}
		build := func(items []domain.Item, i int, many bool) (map[string]any, error) {
			data, err := fileContent(c, format, field, items, many)
			if err != nil {
				return nil, err
			}
			if len(data) > FileMaxBytes {
				return nil, fmt.Errorf("the file would be %d MB; the limit is %d MB", len(data)>>20, FileMaxBytes>>20)
			}
			name, err := c.String("fileName", i)
			if err != nil {
				return nil, err
			}
			if name = strings.TrimSpace(name); name == "" {
				name = "file" + f.ext
			}
			mt := rawString(c, "mimeType")
			if mt == "" {
				mt = f.mime
			}
			return NewFile(name, mt, data), nil
		}
		if rawString(c, "scope") == "all" {
			file, err := build(c.Input(), 0, true)
			if err != nil {
				return nil, err
			}
			m := domain.Item{"count": len(c.Input())}
			SetPath(m, out, file)
			return nodes.Main([]domain.Item{m}), nil
		}
		res := make([]domain.Item, 0, len(c.Input()))
		for i, it := range c.Input() {
			file, err := build([]domain.Item{it}, i, false)
			if err != nil {
				return nil, fmt.Errorf("item %d: %w", i, err)
			}
			m := copyItem(it)
			SetPath(m, out, file)
			res = append(res, m)
		}
		return nodes.Main(res), nil
	})
}

func fileContent(c nodes.Context, format, field string, items []domain.Item, many bool) ([]byte, error) {
	values := make([]any, len(items))
	for i, it := range items {
		if field == "" {
			values[i] = map[string]any(it)
		} else {
			values[i] = GetPath(it, field)
		}
	}
	switch format {
	case "json":
		var v any = values
		if !many && len(values) == 1 {
			v = values[0]
		}
		if p, _ := c.Raw("pretty").(bool); p {
			return json.MarshalIndent(v, "", "  ")
		}
		return json.Marshal(v)
	case "csv":
		delim, err := csvDelimiter(rawString(c, "delimiter"), "")
		if err != nil {
			return nil, err
		}
		var rows []domain.Item
		for _, v := range values {
			switch x := v.(type) {
			case string: // already CSV text
				if len(values) == 1 {
					return []byte(x), nil
				}
				return nil, fmt.Errorf("the content field holds CSV text; use one file per item")
			case []any:
				for _, e := range x {
					if m, ok := e.(map[string]any); ok {
						rows = append(rows, m)
					}
				}
			case map[string]any:
				rows = append(rows, x)
			}
		}
		s, err := buildCSV(rows, fieldList(c.Raw("columns")), delim, true)
		return []byte(s), err
	}
	if field == "" {
		return nil, fmt.Errorf("choose the content field")
	}
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = stringValue(v)
	}
	return []byte(strings.Join(parts, "\n")), nil
}

func fileRead() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.fileRead", DisplayName: "Read a file", Category: "data", Icon: "file-input", Kind: nodes.KindAction,
		Description: "Reads a file carried by an item as text, as JSON, or as CSV rows (one item per row).",
		Params: []nodes.ParamSpec{
			{Name: "field", Label: "File field", Type: nodes.TString, Default: "file", NoExpr: true},
			{Name: "as", Label: "Read as", Type: nodes.TOptions, Default: "text", NoExpr: true, Options: []nodes.Option{
				{Value: "text", Label: "Text"}, {Value: "json", Label: "JSON"}, {Value: "csv", Label: "CSV rows (one item per row)"}}},
			{Name: "delimiter", Advanced: true, Label: "Separator", Type: nodes.TString, NoExpr: true, ShowIf: map[string][]string{"as": {"csv"}}, Description: csvDelimiterHelp},
			{Name: "header", Advanced: true, Label: "First row has column names", Type: nodes.TBoolean, Default: true, NoExpr: true, ShowIf: map[string][]string{"as": {"csv"}}},
			{Name: "parseNumbers", Advanced: true, Label: "Turn numbers into numbers", Type: nodes.TBoolean, Default: false, NoExpr: true, ShowIf: map[string][]string{"as": {"csv"}}},
			{Name: "output", Advanced: true, Label: "Result field", Type: nodes.TString, NoExpr: true, Placeholder: "text or data", ShowIf: map[string][]string{"as": {"text", "json"}}},
		},
		AgentHints: `Reads the file object {"fileName","mimeType","data"(Base64)} found at "field". as "text" adds "text" (plus fileName); as "json" adds "data"; ` +
			`as "csv" outputs one item per row, and finds the separator (comma, semicolon or tab) by itself; parseNumbers reads 1234.50 as well as 1.234,50. Example: {"field":"attachment","as":"csv","parseNumbers":true}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		field := rawString(c, "field")
		as := rawString(c, "as")
		out := []domain.Item{}
		for i, it := range c.Input() {
			data, name, _, err := ReadFile(GetPath(it, field))
			if err != nil {
				return nil, fmt.Errorf("item %d, field %s: %w", i, field, err)
			}
			if len(data) > FileMaxBytes {
				return nil, fmt.Errorf("item %d: the file is larger than %d MB", i, FileMaxBytes>>20)
			}
			text := strings.TrimPrefix(string(data), "\ufeff")
			switch as {
			case "csv":
				delim, err := csvDelimiter(rawString(c, "delimiter"), text)
				if err != nil {
					return nil, err
				}
				header := true
				if b, ok := c.Raw("header").(bool); ok {
					header = b
				}
				nums, _ := c.Raw("parseNumbers").(bool)
				rows, err := parseCSV(text, delim, header, nums, true)
				if err != nil {
					return nil, fmt.Errorf("item %d (%s): %w", i, name, err)
				}
				for _, row := range rows {
					nodes.From(c, row, it)
				}
				out = append(out, rows...)
			case "json":
				var v any
				if err := json.Unmarshal([]byte(text), &v); err != nil {
					return nil, fmt.Errorf("item %d (%s) is not valid JSON: %w", i, name, err)
				}
				m := copyItem(it)
				o, _ := outputName(c, i, "data")
				SetPath(m, o, v)
				out = append(out, m)
			default:
				m := copyItem(it)
				o, _ := outputName(c, i, "text")
				SetPath(m, o, text)
				out = append(out, m)
			}
		}
		return nodes.Main(out), nil
	})
}
