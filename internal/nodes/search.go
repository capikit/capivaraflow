package nodes

import (
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Search finds step types by words, any of them, the best match first: a step
// whose name has the word comes before one that only mentions it. An empty
// query lists them all, in the catalog's order.
func (r *Registry) Search(query string) []Descriptor {
	return ranked(r.List(), query, func(d Descriptor) Descriptor { return d })
}

// SearchShelved finds steps of official modules that are not installed.
func (r *Registry) SearchShelved(query string) []Shelved {
	r.mu.RLock()
	all := make([]Shelved, 0, len(r.shelf))
	for _, s := range r.shelf {
		all = append(all, s)
	}
	r.mu.RUnlock()
	sort.Slice(all, func(i, j int) bool { return all[i].Type < all[j].Type })
	if strings.TrimSpace(query) == "" {
		return nil
	}
	return ranked(all, query, func(s Shelved) Descriptor { return s.Descriptor })
}

// Near are the types closest to one that does not exist: "core.form" is
// trigger.form, "sendEmail" is email.send.
func (r *Registry) Near(typ string) []string {
	var out []string
	for _, d := range r.Search(strings.Join(splitWords(typ), " ")) {
		if !d.Disabled && d.score(splitWords(typ)) >= inName && len(out) < 4 {
			out = append(out, d.Type)
		}
	}
	return out
}

// How much a word counts, by where a step has it.
const (
	inName  = 6 // its type or its name
	inText  = 2 // its description
	inside  = 1 // in the middle of a word of either
	tooWeak = 3 // a match this many times weaker than the best says nothing
)

func ranked[T any](list []T, query string, of func(T) Descriptor) []T {
	words := splitWords(query)
	if len(words) == 0 {
		if strings.TrimSpace(query) != "" {
			return nil
		}
		return list
	}
	type hit struct {
		item  T
		score int
	}
	var hits []hit
	best := 0
	for _, it := range list {
		if n := of(it).score(words); n > 0 {
			hits = append(hits, hit{it, n})
			best = max(best, n)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	out := make([]T, 0, len(hits))
	for _, h := range hits {
		if h.score*tooWeak >= best {
			out = append(out, h.item)
		}
	}
	return out
}

func (d Descriptor) score(words []string) int {
	name, text := splitWords(d.Type+" "+d.DisplayName+" "+d.Product), splitWords(d.Description+" "+d.Category)
	all := strings.ToLower(d.Type + " " + d.DisplayName + " " + d.Description)
	n := 0
	for _, w := range words {
		same := func(x string) bool {
			return x == w || len(w) >= 4 && strings.HasPrefix(x, w) || len(x) >= 4 && strings.HasPrefix(w, x)
		}
		switch {
		case slices.ContainsFunc(name, same):
			n += inName
		case slices.ContainsFunc(text, same):
			n += inText
		case len(w) >= 3 && strings.Contains(all, w):
			n += inside
		}
	}
	return n
}

// splitWords are the words of a text or of a type's name ("sendMessage",
// "http.request"), in lower case.
func splitWords(s string) []string {
	var out []string
	var w []rune
	end := func() {
		if len(w) > 0 {
			out = append(out, strings.ToLower(string(w)))
			w = nil
		}
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			end()
			continue
		}
		if unicode.IsUpper(r) && len(w) > 0 && !unicode.IsUpper(w[len(w)-1]) {
			end()
		}
		w = append(w, r)
	}
	end()
	return out
}
