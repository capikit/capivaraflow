// Package mdpagetest has a stand-in for a model that translates pages, for
// the tests of what compares and writes them.
package mdpagetest

import (
	"regexp"
	"strings"
)

var (
	word    = regexp.MustCompile(`\p{L}+`)
	asIs    = regexp.MustCompile("`+[^`]*`+|\\*\\*[^*]+\\*\\*|\\]\\([^)]*\\)|https?://\\S+|[\\w.]+@[\\w.]+|\\[![A-Z]+\\]|&[a-z]+;")
	comment = regexp.MustCompile(`(?m)(^|\s)(#|//)\s.*$`)
	prose   = regexp.MustCompile(`[.!?]\s*$`)
)

// Other writes a page in a made-up language: each word a person reads gets
// "ez" at its end, and what a translation leaves alone (code, names in bold,
// addresses) stays.
func Other(md string) string {
	out := strings.SplitAfter(md, "\n")
	info := ""
	for i := 0; i < len(out); i++ {
		line := strings.TrimSpace(out[i])
		if mark, ok := strings.CutPrefix(line, "```"); ok {
			info = strings.TrimSpace(mark)
			end := i + 1
			for end < len(out) && !strings.HasPrefix(strings.TrimSpace(out[end]), "```") {
				end++
			}
			block := out[i+1 : end]
			for j := range block {
				if info == "" || info == "text" {
					if all(block, prose) {
						block[j] = Words(block[j])
					}
				} else {
					block[j] = comment.ReplaceAllStringFunc(block[j], Words)
				}
			}
			i = end
			continue
		}
		out[i] = Words(out[i])
	}
	return strings.Join(out, "")
}

// Words writes a sentence in the made-up language.
func Words(s string) string {
	var kept []string
	s = asIs.ReplaceAllStringFunc(s, func(m string) string {
		kept = append(kept, m)
		return "\x01"
	})
	s = word.ReplaceAllString(s, "${0}ez")
	for _, k := range kept {
		s = strings.Replace(s, "\x01", k, 1)
	}
	return s
}

func all(lines []string, re *regexp.Regexp) bool {
	for _, l := range lines {
		if strings.TrimSpace(l) != "" && !re.MatchString(l) {
			return false
		}
	}
	return true
}
