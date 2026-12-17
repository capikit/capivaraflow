package align

import (
	"strings"
	"unicode"
)

// Syllables counts the syllables of one word, roughly: groups of vowels,
// split where Portuguese and Spanish make a hiatus (two strong vowels, or an
// accented i/u) and joined where they make a diphthong (a weak i/u next to a
// strong vowel). English counts vowel groups and drops a silent final e.
// A word without vowels (an abbreviation) counts one.
func Syllables(word, lang string) int {
	lang = baseLang(lang)
	rs := []rune(strings.ToLower(word))
	letters := rs[:0:0]
	for _, r := range rs {
		if unicode.IsLetter(r) {
			letters = append(letters, r)
		}
	}
	if len(letters) == 0 {
		return 0
	}
	if lang == "en" {
		return englishSyllables(letters)
	}
	vowel := make([]bool, len(letters))
	for i, r := range letters {
		switch {
		case strings.ContainsRune("aeiouáéíóúâêôãõàü", r):
			vowel[i] = true
		case r == 'y': // Spanish "hay", "muy": a vowel when no vowel follows
			vowel[i] = i > 0 && (i+1 == len(letters) || !strings.ContainsRune("aeiouáéíóú", letters[i+1]))
		}
	}
	// The u of qu and gu before e or i is silent.
	for i := 1; i+1 < len(letters); i++ {
		if letters[i] == 'u' && (letters[i-1] == 'q' || letters[i-1] == 'g') && strings.ContainsRune("eiéíê", letters[i+1]) {
			vowel[i] = false
		}
	}
	accented := strings.ContainsAny(string(letters), "áéíóúâêôàãõ")
	count := 0
	for i := 0; i < len(letters); {
		if !vowel[i] {
			i++
			continue
		}
		j := i
		for j < len(letters) && vowel[j] {
			j++
		}
		g := letters[i:j]
		n := 0
		for k, r := range g {
			strong := strings.ContainsRune("aeoáéíóúâêôàãõ", r)
			// ão, ãe, õe are one nasal diphthong.
			if k > 0 && (r == 'o' || r == 'e') && (g[k-1] == 'ã' || g[k-1] == 'õ') {
				strong = false
			}
			if strong {
				n++
			}
		}
		if n == 0 {
			n = 1 // "ui", "iu"
		}
		// Portuguese reads a final unaccented "ia", "io", "ua" after a consonant
		// as two syllables (di-a, ri-o, lu-a).
		if lang == "pt" && !accented && len(g) == 2 && i > 0 && !vowel[i-1] &&
			(j == len(letters) || (j == len(letters)-1 && letters[j] == 's')) &&
			(g[0] == 'i' || g[0] == 'u') && strings.ContainsRune("aeo", g[1]) &&
			!(g[0] == 'u' && (letters[i-1] == 'q' || letters[i-1] == 'g')) {
			n = 2
		}
		count += n
		i = j
	}
	return max(count, 1)
}

func englishSyllables(l []rune) int {
	isV := func(i int) bool {
		r := l[i]
		return strings.ContainsRune("aeiou", r) || (r == 'y' && i > 0)
	}
	count := 0
	for i := 0; i < len(l); i++ {
		if isV(i) && (i == 0 || !isV(i-1)) {
			count++
		}
	}
	n := len(l)
	if count > 1 && n > 2 {
		switch {
		case l[n-1] == 'e' && !(l[n-2] == 'l' && !isV(n-3)) && !isV(n-2): // make, time; not table
			count--
		case l[n-2] == 'e' && l[n-1] == 'd' && l[n-3] != 't' && l[n-3] != 'd' && !isV(n-3): // jumped; not wanted
			count--
		case l[n-2] == 'e' && l[n-1] == 's' && !strings.ContainsRune("sxzhgc", l[n-3]) && !isV(n-3): // makes; not boxes
			count--
		}
	}
	return max(count, 1)
}
