package core

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/andybalholm/cascadia"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
	xhtml "golang.org/x/net/html"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
	"capivaraflow/internal/sheet"
)

// sourceParam is the field holding the text a format node reads.
func sourceParam(def, placeholder string) nodes.ParamSpec {
	return nodes.ParamSpec{Name: "field", Label: "Text field", Type: nodes.TString, Default: def, NoExpr: true, Placeholder: placeholder,
		Description: "Dot path of the field that holds the text."}
}

// ---- HTML ----

func htmlNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.html", DisplayName: "Read HTML", Category: "data", Icon: "code-xml", Kind: nodes.KindAction,
		Description: "Pulls values out of a web page with CSS selectors, or turns HTML into plain text.",
		Params: []nodes.ParamSpec{
			{Name: "operation", Label: "Operation", Type: nodes.TOptions, Default: "extract", NoExpr: true, Options: []nodes.Option{
				{Value: "extract", Label: "Extract values with selectors"},
				{Value: "text", Label: "Turn into plain text"}}},
			sourceParam("data", "data"),
			{Name: "extractions", Label: "Values", Type: nodes.TCollection, ShowIf: map[string][]string{"operation": {"extract"}}, Fields: []nodes.ParamSpec{
				{Name: "name", Label: "Field name", Type: nodes.TString, NoExpr: true, Placeholder: "title"},
				{Name: "selector", Label: "CSS selector", Type: nodes.TString, NoExpr: true, Placeholder: "h1.title, a[href]"},
				{Name: "value", Label: "Take", Type: nodes.TOptions, Default: "text", NoExpr: true, Options: []nodes.Option{
					{Value: "text", Label: "Text"}, {Value: "attribute", Label: "An attribute"},
					{Value: "html", Label: "Inner HTML"}, {Value: "outerHtml", Label: "Whole element HTML"}}},
				{Name: "attribute", Label: "Attribute", Type: nodes.TString, NoExpr: true, Placeholder: "href", ShowIf: map[string][]string{"value": {"attribute"}}},
				{Name: "all", Label: "All matches as a list", Type: nodes.TBoolean, Default: false, NoExpr: true},
			}},
			{Name: "selector", Label: "Only inside", Type: nodes.TString, NoExpr: true, Placeholder: "article", ShowIf: map[string][]string{"operation": {"text"}},
				Description: "Optional CSS selector: only the text of the first match."},
			{Name: "keepInput", Advanced: true, Label: "Keep the item's other fields", Type: nodes.TBoolean, Default: true, NoExpr: true},
			{Name: "output", Advanced: true, Label: "Result field", Type: nodes.TString, Default: "text", NoExpr: true, ShowIf: map[string][]string{"operation": {"text"}}},
		},
		AgentHints: `Use after HTTP Request (text responses arrive as {"data":"<html>..."}). Example: {"field":"data","extractions":[` +
			`{"name":"title","selector":"h1"},{"name":"links","selector":"a[href]","value":"attribute","attribute":"href","all":true},{"name":"price","selector":".price"}]}. ` +
			`Text is trimmed with spaces collapsed; a selector with no match gives null (or [] with all). For one item per match, follow with Expand list. ` +
			`operation "text" turns a page into readable plain text (good before an AI step).`,
	}, func(c nodes.Context) (nodes.Result, error) {
		field := rawString(c, "field")
		keep := true
		if b, ok := c.Raw("keepInput").(bool); ok {
			keep = b
		}
		op := rawString(c, "operation")
		ex := listParam(c, "extractions")
		type compiled struct {
			name, value, attr string
			all               bool
			sel               cascadia.SelectorGroup
		}
		var sels []compiled
		if op != "text" {
			for k, e := range ex {
				name, _ := e["name"].(string)
				s, _ := e["selector"].(string)
				if strings.TrimSpace(name) == "" || strings.TrimSpace(s) == "" {
					return nil, fmt.Errorf("value %d needs a field name and a selector", k+1)
				}
				sg, err := cascadia.ParseGroup(s)
				if err != nil {
					return nil, fmt.Errorf("selector %q: %w", s, err)
				}
				v, _ := e["value"].(string)
				a, _ := e["attribute"].(string)
				all, _ := e["all"].(bool)
				sels = append(sels, compiled{name: strings.TrimSpace(name), value: v, attr: strings.TrimSpace(a), all: all, sel: sg})
			}
		}
		var scope cascadia.SelectorGroup
		if s := rawString(c, "selector"); op == "text" && s != "" {
			sg, err := cascadia.ParseGroup(s)
			if err != nil {
				return nil, fmt.Errorf("selector %q: %w", s, err)
			}
			scope = sg
		}
		out := make([]domain.Item, 0, len(c.Input()))
		for i, it := range c.Input() {
			doc, err := xhtml.Parse(strings.NewReader(stringValue(GetPath(it, field))))
			if err != nil {
				return nil, fmt.Errorf("item %d: %w", i, err)
			}
			m := domain.Item{}
			if keep {
				m = copyItem(it)
			}
			if op == "text" {
				root := doc
				if scope != nil {
					root = cascadia.Query(doc, scope)
				}
				name, _ := outputName(c, i, "text")
				if root == nil {
					SetPath(m, name, "")
				} else {
					SetPath(m, name, htmlText(root))
				}
				out = append(out, m)
				continue
			}
			for _, s := range sels {
				if s.all {
					list := []any{}
					for _, n := range cascadia.QueryAll(doc, s.sel) {
						list = append(list, nodeValue(n, s.value, s.attr))
					}
					SetPath(m, s.name, list)
				} else if n := cascadia.Query(doc, s.sel); n != nil {
					SetPath(m, s.name, nodeValue(n, s.value, s.attr))
				} else {
					SetPath(m, s.name, nil)
				}
			}
			out = append(out, m)
		}
		return nodes.Main(out), nil
	})
}

func nodeValue(n *xhtml.Node, what, attr string) any {
	switch what {
	case "attribute":
		for _, a := range n.Attr {
			if strings.EqualFold(a.Key, attr) {
				return a.Val
			}
		}
		return nil
	case "html":
		var b bytes.Buffer
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			_ = xhtml.Render(&b, ch)
		}
		return strings.TrimSpace(b.String())
	case "outerHtml":
		var b bytes.Buffer
		_ = xhtml.Render(&b, n)
		return b.String()
	}
	return collapseSpace(innerText(n))
}

var spaceRe = regexp.MustCompile(`[ \t\r\f\v\x{00a0}]+`)

func collapseSpace(s string) string {
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}

func innerText(n *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.TextNode {
			b.WriteString(n.Data)
			return
		}
		if n.Type == xhtml.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return b.String()
}

var blockTags = map[string]bool{"p": true, "div": true, "br": true, "li": true, "tr": true, "h1": true, "h2": true, "h3": true,
	"h4": true, "h5": true, "h6": true, "section": true, "article": true, "header": true, "footer": true, "ul": true, "ol": true,
	"table": true, "blockquote": true, "pre": true, "hr": true, "title": true, "nav": true, "main": true, "aside": true, "form": true}

// htmlText renders HTML as readable text: blocks on their own lines.
func htmlText(n *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		switch n.Type {
		case xhtml.TextNode:
			b.WriteString(spaceRe.ReplaceAllString(strings.ReplaceAll(n.Data, "\n", " "), " "))
			return
		case xhtml.ElementNode:
			switch n.Data {
			case "script", "style", "noscript", "template", "head":
				if n.Data != "head" {
					return
				}
			}
			if n.Data == "li" {
				b.WriteString("\n- ")
			} else if blockTags[n.Data] {
				b.WriteString("\n")
			}
			if n.Data == "td" || n.Data == "th" {
				b.WriteString(" ")
			}
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
		if n.Type == xhtml.ElementNode && blockTags[n.Data] && n.Data != "li" {
			b.WriteString("\n")
		}
	}
	walk(n)
	lines := strings.Split(b.String(), "\n")
	out := make([]string, 0, len(lines))
	blank := false
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || l == "-" {
			if !blank && len(out) > 0 {
				out = append(out, "")
			}
			blank = true
			continue
		}
		blank = false
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// ---- XML ----

func xmlNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.xml", DisplayName: "XML", Category: "data", Icon: "file-code", Kind: nodes.KindAction,
		Description: "Converts XML text into an object, or an object into XML text.",
		Params: []nodes.ParamSpec{
			{Name: "operation", Label: "Operation", Type: nodes.TOptions, Default: "toObject", NoExpr: true, Options: []nodes.Option{
				{Value: "toObject", Label: "XML text to object"}, {Value: "toXml", Label: "Object to XML text"}}},
			{Name: "field", Label: "Field", Type: nodes.TString, Default: "data", NoExpr: true, Placeholder: "data",
				Description: "The XML text, or the object to convert. For object to XML, empty means the whole item."},
			{Name: "output", Advanced: true, Label: "Result field", Type: nodes.TString, NoExpr: true, Placeholder: "same as the field (XML text: xml)"},
			{Name: "attrPrefix", Advanced: true, Label: "Attribute prefix", Type: nodes.TString, Default: "@", NoExpr: true,
				Description: "Attributes become fields starting with this text."},
			{Name: "textKey", Advanced: true, Label: "Text field name", Type: nodes.TString, Default: "#text", NoExpr: true,
				Description: "Holds an element's text when it also has attributes or children."},
			{Name: "alwaysList", Advanced: true, Label: "Always use lists for child elements", Type: nodes.TBoolean, Default: false, NoExpr: true,
				ShowIf: map[string][]string{"operation": {"toObject"}}, Description: "Keeps the shape stable whether an element appears once or many times."},
			{Name: "rootName", Advanced: true, Label: "Root element", Type: nodes.TString, NoExpr: true, Placeholder: "automatic",
				ShowIf: map[string][]string{"operation": {"toXml"}}, Description: "Empty: the object's single key, or root."},
			{Name: "indent", Advanced: true, Label: "Indent", Type: nodes.TBoolean, Default: true, NoExpr: true, ShowIf: map[string][]string{"operation": {"toXml"}}},
			{Name: "declaration", Advanced: true, Label: "Add <?xml?> declaration", Type: nodes.TBoolean, Default: true, NoExpr: true, ShowIf: map[string][]string{"operation": {"toXml"}}},
		},
		AgentHints: `toObject: <order id="7"><item>a</item><item>b</item></order> becomes {"order":{"@id":"7","item":["a","b"]}} (values stay text). ` +
			`toXml is the reverse: fields starting with "@" are attributes, "#text" is the text, lists repeat the element. ` +
			`Example: {"operation":"toXml","field":"","rootName":"invoice","output":"xml"}.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		op := rawString(c, "operation")
		field := rawString(c, "field")
		prefix, _ := c.Raw("attrPrefix").(string)
		textKey, _ := c.Raw("textKey").(string)
		if textKey == "" {
			textKey = "#text"
		}
		out := make([]domain.Item, 0, len(c.Input()))
		for i, it := range c.Input() {
			m := copyItem(it)
			if op == "toXml" {
				var v any = map[string]any(it)
				if field != "" {
					v = GetPath(it, field)
				}
				indent, _ := c.Raw("indent").(bool)
				decl, _ := c.Raw("declaration").(bool)
				s, err := toXML(v, rawString(c, "rootName"), prefix, textKey, indent, decl)
				if err != nil {
					return nil, fmt.Errorf("item %d: %w", i, err)
				}
				name, _ := outputName(c, i, "xml")
				SetPath(m, name, s)
			} else {
				always, _ := c.Raw("alwaysList").(bool)
				v, err := fromXML(stringValue(GetPath(it, field)), prefix, textKey, always)
				if err != nil {
					return nil, fmt.Errorf("item %d: %w", i, err)
				}
				def := field
				if def == "" {
					def = "data"
				}
				name, _ := outputName(c, i, def)
				SetPath(m, name, v)
			}
			out = append(out, m)
		}
		return nodes.Main(out), nil
	})
}

type xmlElem struct {
	name     string
	attrs    []xml.Attr
	children []*xmlElem
	text     strings.Builder
}

func fromXML(s, prefix, textKey string, always bool) (map[string]any, error) {
	dec := xml.NewDecoder(strings.NewReader(s))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	dec.AutoClose = xml.HTMLAutoClose
	var stack []*xmlElem
	var root *xmlElem
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("not valid XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			e := &xmlElem{name: t.Name.Local, attrs: t.Attr}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.children = append(p.children, e)
			} else if root == nil {
				root = e
			}
			stack = append(stack, e)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(t)
			}
		}
	}
	if root == nil {
		return nil, fmt.Errorf("no XML element found")
	}
	return map[string]any{root.name: xmlValue(root, prefix, textKey, always)}, nil
}

func xmlValue(e *xmlElem, prefix, textKey string, always bool) any {
	text := strings.TrimSpace(e.text.String())
	if len(e.attrs) == 0 && len(e.children) == 0 {
		return text
	}
	m := map[string]any{}
	for _, a := range e.attrs {
		if a.Name.Space == "xmlns" || a.Name.Local == "xmlns" {
			continue
		}
		m[prefix+a.Name.Local] = a.Value
	}
	for _, ch := range e.children {
		v := xmlValue(ch, prefix, textKey, always)
		switch cur := m[ch.name].(type) {
		case nil:
			if always {
				m[ch.name] = []any{v}
			} else {
				m[ch.name] = v
			}
		case []any:
			m[ch.name] = append(cur, v)
		default:
			m[ch.name] = []any{cur, v}
		}
	}
	if text != "" {
		m[textKey] = text
	}
	return m
}

var xmlNameRe = regexp.MustCompile(`[^A-Za-z0-9_.\-:]`)

func xmlName(s string) string {
	s = xmlNameRe.ReplaceAllString(s, "_")
	if s == "" {
		return "_"
	}
	if r, _ := utf8.DecodeRuneInString(s); (r >= '0' && r <= '9') || r == '-' || r == '.' {
		s = "_" + s
	}
	return s
}

func toXML(v any, root, prefix, textKey string, indent, decl bool) (string, error) {
	v = normalize(v)
	if root == "" {
		if m, ok := v.(map[string]any); ok && len(m) == 1 {
			for k, inner := range m {
				_, isList := inner.([]any)
				attr := prefix != "" && strings.HasPrefix(k, prefix)
				if !isList && !attr && k != textKey {
					root, v = k, inner
				}
			}
		}
	}
	if root == "" {
		root = "root"
	}
	var b strings.Builder
	if decl {
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
		if indent {
			b.WriteString("\n")
		}
	}
	writeXML(&b, root, v, prefix, textKey, indent, 0)
	return strings.TrimRight(b.String(), "\n"), nil
}

func escXML(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func writeXML(b *strings.Builder, name string, v any, prefix, textKey string, indent bool, depth int) {
	if list, ok := v.([]any); ok {
		for _, e := range list {
			writeXML(b, name, e, prefix, textKey, indent, depth)
		}
		return
	}
	pad := ""
	if indent {
		pad = strings.Repeat("  ", depth)
	}
	name = xmlName(name)
	b.WriteString(pad + "<" + name)
	m, isMap := v.(map[string]any)
	if !isMap {
		if v == nil {
			b.WriteString("/>")
		} else {
			b.WriteString(">" + escXML(scalarText(v)) + "</" + name + ">")
		}
		if indent {
			b.WriteString("\n")
		}
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var children []string
	text := ""
	for _, k := range keys {
		switch {
		case prefix != "" && strings.HasPrefix(k, prefix):
			b.WriteString(" " + xmlName(strings.TrimPrefix(k, prefix)) + `="` + escXML(scalarText(m[k])) + `"`)
		case k == textKey:
			text = scalarText(m[k])
		default:
			children = append(children, k)
		}
	}
	if len(children) == 0 {
		if text == "" {
			b.WriteString("/>")
		} else {
			b.WriteString(">" + escXML(text) + "</" + name + ">")
		}
		if indent {
			b.WriteString("\n")
		}
		return
	}
	b.WriteString(">")
	if text != "" {
		b.WriteString(escXML(text))
	}
	if indent {
		b.WriteString("\n")
	}
	for _, k := range children {
		writeXML(b, k, m[k], prefix, textKey, indent, depth+1)
	}
	b.WriteString(pad + "</" + name + ">")
	if indent {
		b.WriteString("\n")
	}
}

func scalarText(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return stringValue(v)
}

// ---- Markdown ----

func markdownNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.markdown", DisplayName: "Markdown", Category: "data", Icon: "file-type", Kind: nodes.KindAction,
		Description: "Converts Markdown to HTML (for e-mails and pages), or HTML to Markdown (for AI steps and notes).",
		Params: []nodes.ParamSpec{
			{Name: "operation", Label: "Operation", Type: nodes.TOptions, Default: "toHtml", NoExpr: true, Options: []nodes.Option{
				{Value: "toHtml", Label: "Markdown to HTML"}, {Value: "toMarkdown", Label: "HTML to Markdown"}}},
			sourceParam("text", "text"),
			{Name: "allowHtml", Advanced: true, Label: "Keep raw HTML found in the Markdown", Type: nodes.TBoolean, Default: false, NoExpr: true,
				ShowIf: map[string][]string{"operation": {"toHtml"}}, Description: "Off: raw HTML is left out, safer for text from outside."},
			{Name: "output", Advanced: true, Label: "Result field", Type: nodes.TString, NoExpr: true, Placeholder: "html or markdown"},
		},
		AgentHints: `Markdown to HTML supports headings, lists, links, images, code, quotes, tables, strikethrough and task lists. ` +
			`Example before an e-mail step: {"operation":"toHtml","field":"report","output":"html"}. HTML to Markdown: {"operation":"toMarkdown","field":"data"} adds "markdown".`,
	}, func(c nodes.Context) (nodes.Result, error) {
		op := rawString(c, "operation")
		field := rawString(c, "field")
		allow, _ := c.Raw("allowHtml").(bool)
		opts := []goldmark.Option{goldmark.WithExtensions(extension.GFM)}
		if allow {
			opts = append(opts, goldmark.WithRendererOptions(html.WithUnsafe()))
		}
		md := goldmark.New(opts...)
		out := make([]domain.Item, 0, len(c.Input()))
		for i, it := range c.Input() {
			src := stringValue(GetPath(it, field))
			m := copyItem(it)
			if op == "toMarkdown" {
				s, err := htmlToMarkdown(src)
				if err != nil {
					return nil, fmt.Errorf("item %d: %w", i, err)
				}
				name, _ := outputName(c, i, "markdown")
				SetPath(m, name, s)
			} else {
				var b bytes.Buffer
				if err := md.Convert([]byte(src), &b); err != nil {
					return nil, fmt.Errorf("item %d: %w", i, err)
				}
				name, _ := outputName(c, i, "html")
				SetPath(m, name, strings.TrimRight(b.String(), "\n"))
			}
			out = append(out, m)
		}
		return nodes.Main(out), nil
	})
}

// htmlToMarkdown writes common HTML as Markdown; unknown tags keep their text.
func htmlToMarkdown(s string) (string, error) {
	doc, err := xhtml.Parse(strings.NewReader(s))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	type listCtx struct {
		ordered bool
		n       int
	}
	var lists []*listCtx
	var walk func(*xhtml.Node)
	children := func(n *xhtml.Node) {
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	block := func() {
		cur := b.String()
		if cur == "" || strings.HasSuffix(cur, "\n\n") {
			return
		}
		if strings.HasSuffix(cur, "\n") {
			b.WriteString("\n")
		} else {
			b.WriteString("\n\n")
		}
	}
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.TextNode {
			t := spaceRe.ReplaceAllString(strings.ReplaceAll(n.Data, "\n", " "), " ")
			if strings.TrimSpace(t) == "" && (strings.HasSuffix(b.String(), "\n") || b.Len() == 0) {
				return
			}
			if strings.HasSuffix(b.String(), "\n") {
				t = strings.TrimLeft(t, " ")
			}
			b.WriteString(t)
			return
		}
		if n.Type != xhtml.ElementNode {
			children(n)
			return
		}
		attr := func(k string) string {
			for _, a := range n.Attr {
				if a.Key == k {
					return a.Val
				}
			}
			return ""
		}
		switch n.Data {
		case "script", "style", "head", "noscript", "template":
			return
		case "h1", "h2", "h3", "h4", "h5", "h6":
			block()
			b.WriteString(strings.Repeat("#", int(n.Data[1]-'0')) + " " + collapseSpace(innerText(n)))
			block()
		case "p", "div", "section", "article", "main", "header", "footer":
			block()
			children(n)
			block()
		case "br":
			b.WriteString("  \n")
		case "hr":
			block()
			b.WriteString("---")
			block()
		case "strong", "b":
			b.WriteString("**" + collapseSpace(innerText(n)) + "**")
		case "em", "i":
			b.WriteString("_" + collapseSpace(innerText(n)) + "_")
		case "del", "s", "strike":
			b.WriteString("~~" + collapseSpace(innerText(n)) + "~~")
		case "code":
			if n.Parent != nil && n.Parent.Data == "pre" {
				b.WriteString(innerText(n))
				return
			}
			b.WriteString("`" + innerText(n) + "`")
		case "pre":
			block()
			b.WriteString("```\n" + strings.TrimRight(innerText(n), "\n") + "\n```")
			block()
		case "a":
			text := collapseSpace(innerText(n))
			if href := attr("href"); href != "" {
				b.WriteString("[" + text + "](" + href + ")")
			} else {
				b.WriteString(text)
			}
		case "img":
			b.WriteString("![" + attr("alt") + "](" + attr("src") + ")")
		case "ul", "ol":
			if len(lists) == 0 {
				block()
			}
			lists = append(lists, &listCtx{ordered: n.Data == "ol"})
			children(n)
			lists = lists[:len(lists)-1]
			if len(lists) == 0 {
				block()
			}
		case "li":
			if !strings.HasSuffix(b.String(), "\n") && b.Len() > 0 {
				b.WriteString("\n")
			}
			marker := "- "
			if len(lists) > 0 {
				l := lists[len(lists)-1]
				l.n++
				if l.ordered {
					marker = strconv.Itoa(l.n) + ". "
				}
			}
			depth := len(lists) - 1
			if depth < 0 {
				depth = 0
			}
			b.WriteString(strings.Repeat("  ", depth) + marker)
			children(n)
		case "blockquote":
			block()
			inner, _ := htmlToMarkdownNode(n)
			for _, l := range strings.Split(strings.TrimSpace(inner), "\n") {
				b.WriteString("> " + l + "\n")
			}
			block()
		default:
			children(n)
		}
	}
	walk(doc)
	out := strings.TrimSpace(b.String())
	return regexp.MustCompile(`\n{3,}`).ReplaceAllString(out, "\n\n"), nil
}

// htmlToMarkdownNode converts the children of one node (block quotes).
func htmlToMarkdownNode(n *xhtml.Node) (string, error) {
	var b bytes.Buffer
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		_ = xhtml.Render(&b, ch)
	}
	return htmlToMarkdown(b.String())
}

// ---- CSV ----

var csvDelimiterHelp = `One character; "\t" or "tab" for tab. Empty: found by itself when reading, a comma when writing.`

func csvNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.csv", DisplayName: "CSV", Category: "data", Icon: "sheet", Kind: nodes.KindAction,
		Description: "Reads CSV text into one item per row, or writes items as CSV text.",
		Params: []nodes.ParamSpec{
			{Name: "operation", Label: "Operation", Type: nodes.TOptions, Default: "parse", NoExpr: true, Options: []nodes.Option{
				{Value: "parse", Label: "CSV text to items"}, {Value: "build", Label: "Items to CSV text"}}},
			{Name: "field", Label: "Text field", Type: nodes.TString, Default: "data", NoExpr: true, ShowIf: map[string][]string{"operation": {"parse"}}},
			{Name: "columns", Label: "Columns", Type: nodes.TString, NoExpr: true, Placeholder: "name, email, address.city",
				ShowIf: map[string][]string{"operation": {"build"}}, Description: "Separated by commas, in order. Empty: every field, sorted by name."},
			{Name: "delimiter", Advanced: true, Label: "Separator", Type: nodes.TString, NoExpr: true, Description: csvDelimiterHelp},
			{Name: "header", Advanced: true, Label: "First row has column names", Type: nodes.TBoolean, Default: true, NoExpr: true},
			{Name: "parseNumbers", Advanced: true, Label: "Turn numbers into numbers", Type: nodes.TBoolean, Default: false, NoExpr: true, ShowIf: map[string][]string{"operation": {"parse"}}},
			{Name: "relaxed", Advanced: true, Label: "Accept loose quotes", Type: nodes.TBoolean, Default: false, NoExpr: true, ShowIf: map[string][]string{"operation": {"parse"}},
				Description: "Reads files with stray quote marks instead of failing."},
			{Name: "output", Advanced: true, Label: "Result field", Type: nodes.TString, Default: "csv", NoExpr: true, ShowIf: map[string][]string{"operation": {"build"}}},
		},
		AgentHints: `parse: {"operation":"parse","field":"data","parseNumbers":true} gives one item per row with the header names as fields (no header: column1, column2…). The separator (comma, semicolon or tab) is found by itself, and parseNumbers reads 1234.50 as well as 1.234,50. ` +
			`build: one item out with {"csv":"...", "count": n} from all input items; {"operation":"build","columns":"name,email"}. Nested values are written as JSON. To save as a file, follow with Make a file.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		text := ""
		if in := c.Input(); len(in) > 0 && rawString(c, "operation") != "build" {
			text = stringValue(GetPath(in[0], rawString(c, "field")))
		}
		delim, err := csvDelimiter(rawString(c, "delimiter"), text)
		if err != nil {
			return nil, err
		}
		header := true
		if b, ok := c.Raw("header").(bool); ok {
			header = b
		}
		if rawString(c, "operation") == "build" {
			s, err := buildCSV(c.Input(), fieldList(c.Raw("columns")), delim, header)
			if err != nil {
				return nil, err
			}
			name := rawString(c, "output")
			if name == "" {
				name = "csv"
			}
			m := domain.Item{"count": len(c.Input())}
			SetPath(m, name, s)
			return nodes.Main([]domain.Item{m}), nil
		}
		field := rawString(c, "field")
		nums, _ := c.Raw("parseNumbers").(bool)
		relaxed, _ := c.Raw("relaxed").(bool)
		out := []domain.Item{}
		for i, it := range c.Input() {
			rows, err := parseCSV(stringValue(GetPath(it, field)), delim, header, nums, relaxed)
			if err != nil {
				return nil, fmt.Errorf("item %d: %w", i, err)
			}
			for _, row := range rows {
				nodes.From(c, row, it)
			}
			out = append(out, rows...)
		}
		return nodes.Main(out), nil
	})
}

// csvDelimiter is the separator set, or the one the text to read uses.
func csvDelimiter(s, text string) (rune, error) {
	switch s {
	case "":
		return sheet.Separator(text), nil
	case `\t`, "tab", "\t":
		return '\t', nil
	}
	r, size := utf8.DecodeRuneInString(s)
	if size != len(s) || r == '"' || r == '\n' || r == '\r' {
		return 0, fmt.Errorf("separator must be a single character other than a quote or line break")
	}
	return r, nil
}

func parseCSV(s string, delim rune, header, nums, relaxed bool) ([]domain.Item, error) {
	s = strings.TrimPrefix(s, "\ufeff") // spreadsheet exports start with a BOM
	r := csv.NewReader(strings.NewReader(s))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = relaxed
	recs, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("CSV: %w", err)
	}
	var names []string
	if header && len(recs) > 0 {
		names = recs[0]
		for i := range names {
			names[i] = strings.TrimSpace(names[i])
			if names[i] == "" {
				names[i] = "column" + strconv.Itoa(i+1)
			}
		}
		recs = recs[1:]
	}
	var read []func(row int, v string) any // by column, when numbers are wanted
	if nums {
		read = numberColumns(recs, delim)
	}
	out := make([]domain.Item, 0, len(recs))
	for row, rec := range recs {
		m := domain.Item{}
		for i, v := range rec {
			name := "column" + strconv.Itoa(i+1)
			if i < len(names) {
				name = names[i]
			}
			var val any = v
			if nums {
				val = read[i](row, v)
			}
			m[name] = val
		}
		for i := len(rec); i < len(names); i++ {
			m[names[i]] = ""
		}
		out = append(out, m)
	}
	return out, nil
}

// numberColumns turns the numbers of each column into numbers. A column that
// holds nothing else is read as its country writes them ("1.234,50"); in a
// column with words too, only plain numbers are.
func numberColumns(recs [][]string, delim rune) []func(row int, v string) any {
	var cells [][]string
	for row, rec := range recs {
		for i, v := range rec {
			if i == len(cells) {
				cells = append(cells, make([]string, len(recs)))
			}
			cells[i][row] = v
		}
	}
	out := make([]func(int, string) any, len(cells))
	for i, column := range cells {
		if vals, ok := (sheet.Reader{DecimalComma: delim == ';'}).Numbers(column); ok {
			out[i] = func(row int, v string) any {
				if vals[row] == nil {
					return v // an empty cell
				}
				return vals[row]
			}
			continue
		}
		out[i] = func(_ int, v string) any {
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
				return f
			}
			return v
		}
	}
	return out
}

func buildCSV(items []domain.Item, cols []string, delim rune, header bool) (string, error) {
	if len(cols) == 0 {
		seen := map[string]bool{}
		for _, it := range items {
			for k := range it {
				if !seen[k] {
					seen[k] = true
					cols = append(cols, k)
				}
			}
		}
		sort.Strings(cols)
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Comma = delim
	if header {
		if err := w.Write(cols); err != nil {
			return "", err
		}
	}
	for _, it := range items {
		rec := make([]string, len(cols))
		for i, col := range cols {
			rec[i] = scalarText(normalize(GetPath(it, col)))
		}
		if err := w.Write(rec); err != nil {
			return "", err
		}
	}
	w.Flush()
	return b.String(), w.Error()
}

// ---- JSON ----

func jsonNode() nodes.Node {
	return define(nodes.Descriptor{
		Type: "core.json", DisplayName: "JSON text", Category: "data", Icon: "braces", Kind: nodes.KindAction,
		Description: "Reads JSON text into an object, or writes a field or the whole item as JSON text.",
		Params: []nodes.ParamSpec{
			{Name: "operation", Label: "Operation", Type: nodes.TOptions, Default: "parse", NoExpr: true, Options: []nodes.Option{
				{Value: "parse", Label: "JSON text to object"}, {Value: "stringify", Label: "Object to JSON text"}}},
			{Name: "field", Label: "Field", Type: nodes.TString, Default: "data", NoExpr: true,
				Description: "The JSON text, or the value to write. For object to JSON, empty means the whole item."},
			{Name: "output", Advanced: true, Label: "Result field", Type: nodes.TString, NoExpr: true, Placeholder: "same as the field (JSON text: json)"},
			{Name: "merge", Advanced: true, Label: "Put the object's fields on the item", Type: nodes.TBoolean, Default: false, NoExpr: true,
				ShowIf: map[string][]string{"operation": {"parse"}}, Description: "Instead of a result field."},
			{Name: "splitLists", Advanced: true, Label: "One item per element of a list", Type: nodes.TBoolean, Default: false, NoExpr: true,
				ShowIf: map[string][]string{"operation": {"parse"}}, Description: "When the text holds a list, each element becomes an item."},
			{Name: "pretty", Advanced: true, Label: "Indent", Type: nodes.TBoolean, Default: false, NoExpr: true, ShowIf: map[string][]string{"operation": {"stringify"}}},
		},
		AgentHints: `parse: {"operation":"parse","field":"body"} replaces the text with the object; "merge":true spreads its fields onto the item; "splitLists":true turns a JSON list into items. ` +
			`stringify: {"operation":"stringify","field":"","output":"payload"} writes the whole item as text. Bad JSON fails with the position of the error.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		op := rawString(c, "operation")
		field := rawString(c, "field")
		out := []domain.Item{}
		for i, it := range c.Input() {
			if op == "stringify" {
				var v any = map[string]any(it)
				if field != "" {
					v = GetPath(it, field)
				}
				pretty, _ := c.Raw("pretty").(bool)
				var b []byte
				var err error
				if pretty {
					b, err = json.MarshalIndent(v, "", "  ")
				} else {
					b, err = json.Marshal(v)
				}
				if err != nil {
					return nil, fmt.Errorf("item %d: %w", i, err)
				}
				m := copyItem(it)
				name, _ := outputName(c, i, "json")
				SetPath(m, name, string(b))
				out = append(out, m)
				continue
			}
			src := GetPath(it, field)
			var v any
			if s, ok := src.(string); ok {
				if err := json.Unmarshal([]byte(s), &v); err != nil {
					return nil, fmt.Errorf("item %d: %s is not valid JSON: %w", i, field, err)
				}
			} else {
				v = src // already structured: nothing to read
			}
			split, _ := c.Raw("splitLists").(bool)
			merge, _ := c.Raw("merge").(bool)
			vals := []any{v}
			if list, ok := v.([]any); ok && split {
				vals = list
			}
			for _, e := range vals {
				m := copyItem(it)
				if obj, ok := e.(map[string]any); ok && merge {
					DeletePath(m, field)
					for k, x := range obj {
						m[k] = x
					}
				} else {
					def := field
					if def == "" {
						def = "data"
					}
					name, _ := outputName(c, i, def)
					SetPath(m, name, e)
				}
				nodes.From(c, m, it)
				out = append(out, m)
			}
		}
		return nodes.Main(out), nil
	})
}
