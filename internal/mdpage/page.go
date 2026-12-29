// Package mdpage reads a page written in Markdown as the things it is made
// of (headings, code, tables, links, names in bold…) and compares a page
// written from another one with it, saying what is missing in words the
// writer can act on. The assistant uses it to write the pages of a site: a
// model that translates or rewrites fifty pages leaves out a row here and a
// command there, and nobody would notice until a reader does.
package mdpage

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// Page is what a page is made of, each kind in the order it is read.
type Page struct {
	Headings []Heading
	Fences   []Fence
	Tables   []Table
	Notes    []string // the kinds of its highlighted notes: TIP, NOTE, WARNING
	Pictures []Link
	Links    []Link
	Codes    []string // code inside a sentence
	Names    []string // texts in bold
	Items    int      // items of its lists
	Texts    []string // its paragraphs, items and cells without marks: what a person reads
	Said     []string // the same with a stop in the place of names and code, which are the same in every language
	Before   string   // what comes before the first heading
}

// Heading is a heading and how deep it is (1 is the title).
type Heading struct {
	Level int
	Text  string
}

// Fence is a block of code: what follows its marks (yaml, bash…) and its text.
type Fence struct {
	Info, Body string
}

// Table is how large a table is, its heading row not counted.
type Table struct{ Rows, Columns int }

// Link is a link or a picture: its words and its address.
type Link struct{ Words, To string }

var parser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

var noteMark = regexp.MustCompile(`^\[!([A-Z]+)\]\s*`)

// Read takes a page apart.
func Read(md string) Page {
	src := []byte(md)
	var p Page
	var before bytes.Buffer
	doc := parser.Parse(text.NewReader(src))
	_ = ast.Walk(doc, func(n ast.Node, in bool) (ast.WalkStatus, error) {
		if !in {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Heading:
			p.Headings = append(p.Headings, Heading{Level: n.Level, Text: words(n, src)})
		case *ast.FencedCodeBlock:
			info := ""
			if n.Info != nil {
				info = strings.TrimSpace(string(n.Info.Segment.Value(src)))
			}
			p.Fences = append(p.Fences, Fence{Info: info, Body: lines(n, src)})
			return ast.WalkSkipChildren, nil
		case *ast.CodeBlock:
			p.Fences = append(p.Fences, Fence{Body: lines(n, src)})
			return ast.WalkSkipChildren, nil
		case *east.Table:
			t := Table{Rows: n.ChildCount() - 1}
			if h := n.FirstChild(); h != nil {
				t.Columns = h.ChildCount()
			}
			p.Tables = append(p.Tables, t)
		case *ast.Blockquote:
			if m := noteMark.FindStringSubmatch(words(n, src)); m != nil {
				p.Notes = append(p.Notes, m[1])
			}
		case *ast.ListItem:
			p.Items++
		case *ast.Paragraph, *ast.TextBlock, *east.TableCell:
			t := strings.TrimSpace(noteMark.ReplaceAllString(words(n, src), ""))
			if t != "" {
				p.Texts = append(p.Texts, t)
				p.Said = append(p.Said, strings.TrimSpace(noteMark.ReplaceAllString(said(n, src), "")))
			}
			if len(p.Headings) == 0 {
				before.WriteString(t + "\n")
			}
		case *ast.Image:
			p.Pictures = append(p.Pictures, Link{Words: words(n, src), To: string(n.Destination)})
			return ast.WalkSkipChildren, nil
		case *ast.Link:
			p.Links = append(p.Links, Link{Words: words(n, src), To: string(n.Destination)})
		case *ast.AutoLink:
			p.Links = append(p.Links, Link{Words: string(n.Label(src)), To: string(n.URL(src))})
		case *ast.CodeSpan:
			p.Codes = append(p.Codes, words(n, src))
			return ast.WalkSkipChildren, nil
		case *ast.Emphasis:
			if n.Level == 2 {
				p.Names = append(p.Names, words(n, src))
			}
		}
		return ast.WalkContinue, nil
	})
	p.Before = strings.TrimSpace(before.String())
	return p
}

// lines is the text of a block of code.
func lines(n ast.Node, src []byte) string {
	var b strings.Builder
	for i := range n.Lines().Len() {
		s := n.Lines().At(i)
		b.Write(s.Value(src))
	}
	return strings.TrimRight(b.String(), "\n")
}

// words is what a person reads of a node: its text without marks.
func words(n ast.Node, src []byte) string { return read(n, src, false) }

// said is words with a stop in the place of what is in bold and of code.
func said(n ast.Node, src []byte) string { return read(n, src, true) }

func read(n ast.Node, src []byte, said bool) string {
	var b strings.Builder
	var walk func(ast.Node)
	walk = func(n ast.Node) {
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if e, ok := c.(*ast.Emphasis); said && (c.Kind() == ast.KindCodeSpan || ok && e.Level == 2) {
				b.WriteString(". ")
				continue
			}
			switch c := c.(type) {
			case *ast.Text:
				b.Write(c.Value(src))
				if c.SoftLineBreak() || c.HardLineBreak() {
					b.WriteByte(' ')
				}
			case *ast.String:
				b.Write(c.Value)
			case *ast.AutoLink:
				b.Write(c.Label(src))
			case *ast.RawHTML:
			default:
				walk(c)
				if c.Type() == ast.TypeBlock {
					b.WriteByte(' ')
				}
			}
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// Size is how many characters a person reads on the page.
func (p Page) Size() (n int) {
	for _, t := range p.Texts {
		n += utf8.RuneCountInString(t)
	}
	return n
}
