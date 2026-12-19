package agent

import (
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// fold lowercases s and drops its accents ("Cotação" → "cotacao").
func fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, _ := transform.String(t, s) // the transformers never fail on a string
	return strings.ToLower(out)
}

// searchWords are a query's words worth looking for: three letters or more,
// folded ("o painel do dólar" → painel, dolar).
func searchWords(query string) []string {
	var words []string
	for _, w := range strings.FieldsFunc(fold(query), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) >= 3 {
			words = append(words, w)
		}
	}
	return words
}

// rankByWords keeps the items whose text has at least one of the query's
// words, the ones with most words first. An empty query keeps them all.
// A model searches with several words ("cotação moeda dólar euro"); a name
// has only some of them ("Painel do dólar e euro").
func rankByWords[T any](items []T, query string, text func(T) string) []T {
	words := searchWords(query)
	if len(words) == 0 {
		if strings.TrimSpace(query) == "" {
			return items
		}
		// Only short words: look for the whole query.
		words = []string{fold(strings.TrimSpace(query))}
	}
	type hit struct {
		item  T
		score int
	}
	var hits []hit
	for _, it := range items {
		hay, n := fold(text(it)), 0
		for _, w := range words {
			if strings.Contains(hay, w) {
				n++
			}
		}
		if n > 0 {
			hits = append(hits, hit{it, n})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	out := make([]T, len(hits))
	for i, h := range hits {
		out[i] = h.item
	}
	return out
}
