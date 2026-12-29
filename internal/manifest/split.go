package manifest

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
)

// Document is one of the YAML documents of a file.
type Document struct {
	Text []byte
	Line int // how many lines of the file come before it
}

// Placed is the document with blank lines for what comes before it in its
// file, so that an error about it names the line people see there.
func (d Document) Placed() []byte {
	return append(bytes.Repeat([]byte("\n"), d.Line), d.Text...)
}

var separator = regexp.MustCompile(`(?m)^---(?:[ \t]+#.*)?[ \t\r]*$`)

// Split cuts a file into its YAML documents (separated by --- lines),
// leaving out empty ones.
func Split(data []byte) []Document {
	var out []Document
	start, line := 0, 0
	add := func(text []byte) {
		if !blank(text) {
			out = append(out, Document{Text: text, Line: line})
		}
	}
	for _, at := range separator.FindAllIndex(data, -1) {
		add(data[start:at[0]])
		line += bytes.Count(data[start:at[1]], []byte("\n"))
		start = at[1]
	}
	add(data[start:])
	return out
}

// blank reports whether a text holds nothing but comments.
func blank(text []byte) bool {
	for line := range strings.Lines(string(text)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			return false
		}
	}
	return true
}

// kindOrder is the order documents are applied in, so that each finds what
// it uses: tables before what fills them, infrastructure (which goes in one
// go and orders its own kinds) before the workflows and apps on it.
var kindOrder = []string{"table", "infra", "workflow", "app"}

// Rank is the place of a kind (see Kind) in the order documents are applied
// in; one it does not know comes last.
func Rank(kind string) int {
	if i := slices.Index(kindOrder, kind); i >= 0 {
		return i
	}
	return len(kindOrder)
}
