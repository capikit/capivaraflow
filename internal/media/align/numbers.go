package align

import (
	"strconv"
	"strings"
	"unicode"
)

// Numbers in a text are read as words before they are timed: "30" is
// spoken as "trinta" (pt), "treinta" (es) or "thirty" (en), and that is what
// takes time in the audio.

// baseLang reduces a language tag ("pt-BR", "es_MX", "EN") to pt, es or en;
// anything else is read as Portuguese.
func baseLang(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if i := strings.IndexAny(l, "-_"); i > 0 {
		l = l[:i]
	}
	switch l {
	case "es", "en":
		return l
	}
	return "pt"
}

var (
	ptUnits    = []string{"zero", "um", "dois", "três", "quatro", "cinco", "seis", "sete", "oito", "nove", "dez", "onze", "doze", "treze", "catorze", "quinze", "dezesseis", "dezessete", "dezoito", "dezenove"}
	ptTens     = []string{"", "", "vinte", "trinta", "quarenta", "cinquenta", "sessenta", "setenta", "oitenta", "noventa"}
	ptHundreds = []string{"", "cento", "duzentos", "trezentos", "quatrocentos", "quinhentos", "seiscentos", "setecentos", "oitocentos", "novecentos"}

	esUnits    = []string{"cero", "uno", "dos", "tres", "cuatro", "cinco", "seis", "siete", "ocho", "nueve", "diez", "once", "doce", "trece", "catorce", "quince", "dieciséis", "diecisiete", "dieciocho", "diecinueve"}
	esTwenties = []string{"veinte", "veintiuno", "veintidós", "veintitrés", "veinticuatro", "veinticinco", "veintiséis", "veintisiete", "veintiocho", "veintinueve"}
	esTens     = []string{"", "", "", "treinta", "cuarenta", "cincuenta", "sesenta", "setenta", "ochenta", "noventa"}
	esHundreds = []string{"", "ciento", "doscientos", "trescientos", "cuatrocientos", "quinientos", "seiscientos", "setecientos", "ochocientos", "novecientos"}

	enUnits = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen"}
	enTens  = []string{"", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}
)

// below1000 spells 0 < n < 1000.
func below1000(n int64, lang string) string {
	switch lang {
	case "es":
		var parts []string
		h, r := n/100, n%100
		if h > 0 {
			if n == 100 {
				return "cien"
			}
			parts = append(parts, esHundreds[h])
		}
		switch {
		case r == 0:
		case r < 20:
			parts = append(parts, esUnits[r])
		case r < 30:
			parts = append(parts, esTwenties[r-20])
		case r%10 == 0:
			parts = append(parts, esTens[r/10])
		default:
			parts = append(parts, esTens[r/10]+" y "+esUnits[r%10])
		}
		return strings.Join(parts, " ")
	case "en":
		var parts []string
		h, r := n/100, n%100
		if h > 0 {
			parts = append(parts, enUnits[h]+" hundred")
		}
		switch {
		case r == 0:
		case r < 20:
			parts = append(parts, enUnits[r])
		case r%10 == 0:
			parts = append(parts, enTens[r/10])
		default:
			parts = append(parts, enTens[r/10]+" "+enUnits[r%10])
		}
		return strings.Join(parts, " ")
	}
	if n == 100 {
		return "cem"
	}
	var parts []string
	h, r := n/100, n%100
	if h > 0 {
		parts = append(parts, ptHundreds[h])
	}
	switch {
	case r == 0:
	case r < 20:
		parts = append(parts, ptUnits[r])
	case r%10 == 0:
		parts = append(parts, ptTens[r/10])
	default:
		parts = append(parts, ptTens[r/10]+" e "+ptUnits[r%10])
	}
	return strings.Join(parts, " e ")
}

// SpellNumber writes a whole number in words (pt, es or en).
func SpellNumber(n int64, lang string) string {
	lang = baseLang(lang)
	if n < 0 {
		minus := map[string]string{"pt": "menos", "es": "menos", "en": "minus"}[lang]
		return minus + " " + SpellNumber(-n, lang)
	}
	if n == 0 {
		return map[string][]string{"pt": ptUnits, "es": esUnits, "en": enUnits}[lang][0]
	}
	type scale struct {
		value         int64
		one, many     string // "um milhão" / "milhões"
		singularIsOne bool   // "mil", not "um mil"
	}
	var scales []scale
	switch lang {
	case "es":
		scales = []scale{{1e12, "billón", "billones", false}, {1e6, "millón", "millones", false}, {1e3, "mil", "mil", true}}
	case "en":
		scales = []scale{{1e12, "trillion", "trillion", false}, {1e9, "billion", "billion", false}, {1e6, "million", "million", false}, {1e3, "thousand", "thousand", false}}
	default:
		scales = []scale{{1e12, "trilhão", "trilhões", false}, {1e9, "bilhão", "bilhões", false}, {1e6, "milhão", "milhões", false}, {1e3, "mil", "mil", true}}
	}
	var parts []string
	rest := n
	for _, s := range scales {
		q := rest / s.value
		if q == 0 {
			continue
		}
		rest %= s.value
		switch {
		case q == 1 && s.singularIsOne:
			parts = append(parts, s.one)
		case q == 1:
			one := map[string]string{"pt": "um", "es": "un", "en": "one"}[lang]
			parts = append(parts, one+" "+s.one)
		default:
			parts = append(parts, SpellNumber(q, lang)+" "+s.many)
		}
	}
	if rest > 0 {
		r := below1000(rest, lang)
		// Portuguese joins the last group with "e" when it is below 100 or a
		// round hundred ("mil e duzentos", "mil e cinco"); Spanish never does.
		if lang == "pt" && len(parts) > 0 && (rest < 100 || rest%100 == 0) {
			r = "e " + r
		}
		parts = append(parts, r)
	}
	return strings.Join(parts, " ")
}

// spoken returns how a written token is read aloud: numbers become words,
// "%" becomes "por cento"/"por ciento"/"percent", and other tokens stay
// as they are.
func spoken(tok, lang string) string {
	lang = baseLang(lang)
	if !strings.ContainsFunc(tok, unicode.IsDigit) {
		return tok
	}
	var out []string
	rs := []rune(tok)
	for i := 0; i < len(rs); {
		if !unicode.IsDigit(rs[i]) {
			if rs[i] == '%' {
				out = append(out, map[string]string{"pt": "por cento", "es": "por ciento", "en": "percent"}[lang])
			} else if unicode.IsLetter(rs[i]) {
				j := i
				for j < len(rs) && unicode.IsLetter(rs[j]) {
					j++
				}
				out = append(out, string(rs[i:j]))
				i = j
				continue
			}
			i++
			continue
		}
		// A number: digits with thousand separators and one decimal mark.
		j := i
		for j < len(rs) && (unicode.IsDigit(rs[j]) || ((rs[j] == '.' || rs[j] == ',') && j+1 < len(rs) && unicode.IsDigit(rs[j+1]))) {
			j++
		}
		out = append(out, spellWritten(string(rs[i:j]), lang))
		i = j
	}
	return strings.Join(out, " ")
}

// spellWritten reads "1.000", "1,000", "12,50" or "3.5" by the conventions of
// the language: in pt and es "." groups thousands and "," marks decimals, in
// en the other way round. A lone separator followed by exactly three digits
// groups thousands.
func spellWritten(s, lang string) string {
	thousand, decimal := ".", ","
	if lang == "en" {
		thousand, decimal = ",", "."
	}
	intPart, frac := s, ""
	if k := strings.LastIndex(s, decimal); k >= 0 {
		intPart, frac = s[:k], s[k+1:]
	} else if k := strings.LastIndex(s, thousand); k >= 0 && len(s)-k-1 != 3 {
		// "3.5" in Portuguese text is still a decimal.
		intPart, frac = s[:k], s[k+1:]
	}
	intPart = strings.NewReplacer(".", "", ",", "").Replace(intPart)
	n, err := strconv.ParseInt(intPart, 10, 64)
	if err != nil {
		return s
	}
	words := SpellNumber(n, lang)
	if frac == "" {
		return words
	}
	mark := map[string]string{"pt": "vírgula", "es": "coma", "en": "point"}[lang]
	if f, err := strconv.ParseInt(frac, 10, 64); err == nil {
		if lang == "en" || strings.HasPrefix(frac, "0") {
			var ds []string
			for _, d := range frac {
				ds = append(ds, SpellNumber(int64(d-'0'), lang))
			}
			return words + " " + mark + " " + strings.Join(ds, " ")
		}
		return words + " " + mark + " " + SpellNumber(f, lang)
	}
	return words
}
