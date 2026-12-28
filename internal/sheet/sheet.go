// Package sheet reads spreadsheets saved as text (CSV files): which mark keeps
// their values apart and what each column holds, however the country they come
// from writes numbers and dates.
package sheet

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Separator is the mark that keeps the values of a CSV file apart, told from
// its first line: a comma, a semicolon (used where the comma marks decimals)
// or a tab.
func Separator(text string) rune {
	marks := []rune{',', ';', '\t'}
	count := map[rune]int{}
	quoted, seen := false, false
	for _, r := range strings.TrimPrefix(text, "\ufeff") {
		if r == '"' {
			quoted = !quoted
		}
		if quoted {
			continue
		}
		if r == '\n' && seen {
			break
		}
		seen = seen || !unicode.IsSpace(r)
		count[r]++
	}
	best := marks[0]
	for _, m := range marks[1:] {
		if count[m] > count[best] {
			best = m
		}
	}
	return best
}

// Safe stops a cell from being run as a formula by the program that opens the
// file (OWASP): text that starts with =, +, -, @, a tab or a carriage return
// gets a ' in front.
func Safe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// Unsafe undoes Safe, so an exported file comes back as it was.
func Unsafe(s string) string {
	if len(s) > 1 && s[0] == '\'' && strings.ContainsRune("=+-@\t\r", rune(s[1])) {
		return s[1:]
	}
	return s
}

// Kind is what a column holds.
type Kind string

const (
	Text    Kind = "text"
	Number  Kind = "number"
	Boolean Kind = "boolean"
	Date    Kind = "date"
)

// Reader reads the values of a column together, because one alone may not
// tell: "1.234" is a thousand and something next to "1.234,50".
type Reader struct {
	// DecimalComma is how the file writes decimals when its values do not
	// tell: files whose values are kept apart by semicolons use the comma.
	DecimalComma bool
	// Zone is the clock that times written without a time zone are on (nil:
	// UTC).
	Zone *time.Location
}

// Column tells what every value of a column is and gives the values as that:
// numbers, yes or no, dates (a day as 2006-01-02, a moment as RFC 3339).
// It is text unless all of them say otherwise, so nothing is lost: "007" and
// a phone number stay as written. Empty cells are nil, except in text.
func (r Reader) Column(values []string) (Kind, []any) {
	some := false
	number, boolean := true, true
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		some = true
		number = number && !code(v)
		_, yesNo := ParseBool(v)
		boolean = boolean && yesNo
	}
	if some && boolean {
		return Boolean, each(values, func(v string) (any, bool) { yes, ok := ParseBool(v); return yes, ok })
	}
	if some && number {
		if out, ok := r.Numbers(values); ok {
			return Number, out
		}
	}
	if some && r.tellsDays(values) {
		if out, ok := r.Dates(values); ok {
			return Date, out
		}
	}
	return Text, each(values, func(v string) (any, bool) { return v, true }, "")
}

// ParseBool reads a yes or a no as people write it in English, Portuguese and
// Spanish. A letter or a digit alone (S, N, 1) is not taken for one: it may as
// well be a size or an amount.
func ParseBool(s string) (yes, ok bool) {
	switch strings.ToLower(s) {
	case "true", "yes", "sim", "sí", "si", "verdadeiro", "verdadero":
		return true, true
	case "false", "no", "não", "nao", "falso":
		return false, true
	}
	return false, false
}

// each reads the cells of a column; it gives nil as soon as one cannot be
// read. An empty cell is empty, or what is given for it.
func each(values []string, read func(string) (any, bool), empty ...any) []any {
	out := make([]any, len(values))
	for i, v := range values {
		if len(empty) > 0 { // text, kept to the last space
			out[i], _ = read(v)
			continue
		}
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		x, ok := read(v)
		if !ok {
			return nil
		}
		out[i] = x
	}
	return out
}

// code reports digits that name something instead of counting it: 007, a
// phone, a document, a bar code. As a number it would lose zeros or be shown
// as an amount.
func code(v string) bool {
	d := strings.TrimPrefix(v, "-")
	if len(d) > 1 && d[0] == '0' && d[1] >= '0' && d[1] <= '9' {
		return true
	}
	return len(d) > 10 && strings.Trim(d, "0123456789") == ""
}

// ---- numbers ----

var (
	// With the marks that group thousands: 1.234.567 or 1,234,567, a space
	// (also the ones that do not break a line) or an apostrophe.
	grouped = map[byte]*regexp.Regexp{
		'.': regexp.MustCompile(`^[1-9]\d{0,2}([, \x{a0}\x{202f}'’]\d{3})+(\.\d+)?$`),
		',': regexp.MustCompile(`^[1-9]\d{0,2}([. \x{a0}\x{202f}'’]\d{3})+(,\d+)?$`),
	}
	plain = map[byte]*regexp.Regexp{
		'.': regexp.MustCompile(`^(\d+(\.\d*)?|\.\d+)([eE][+-]?\d{1,3})?$`),
		',': regexp.MustCompile(`^(\d+(,\d*)?|,\d+)$`),
	}
	currency = strings.NewReplacer("R$", "", "US$", "", "$", "", "€", "", "£", "", "¥", "")
)

// amount takes what people write around a number: spaces, its sign and one
// currency sign ("-R$ 10,00", "R$ -10,00", "10,00 €").
func amount(s string) (digits string, negative bool) {
	s = strings.TrimSpace(s)
	sign := func() {
		for _, m := range []string{"-", "−"} {
			if rest, ok := strings.CutPrefix(s, m); ok && !negative {
				s, negative = strings.TrimSpace(rest), true
				return
			}
		}
		if rest, ok := strings.CutPrefix(s, "+"); ok {
			s = rest
		}
	}
	sign()
	if strings.Count(s, "$")+strings.Count(s, "€")+strings.Count(s, "£")+strings.Count(s, "¥") == 1 {
		s = strings.TrimSpace(currency.Replace(s))
		sign()
	}
	return s, negative
}

// marks finds how a number writes its decimals: with the dot or the comma, or
// 0 when it does not tell (no mark, or one that may as well group thousands:
// 1.234).
func marks(digits string) byte {
	dot, comma := strings.LastIndexByte(digits, '.'), strings.LastIndexByte(digits, ',')
	if dot >= 0 && comma >= 0 {
		return digits[max(dot, comma)]
	}
	for _, m := range []struct {
		at          int
		mark, other byte
	}{{dot, '.', ','}, {comma, ',', '.'}} {
		if m.at < 0 {
			continue
		}
		if strings.Count(digits, string(m.mark)) > 1 {
			return m.other
		}
		if len(digits)-m.at-1 != 3 || m.at > 3 || m.at == 0 || digits[0] == '0' {
			return m.mark
		}
	}
	return 0
}

func number(digits string, negative bool, mark byte) (float64, bool) {
	if !plain[mark].MatchString(digits) && !grouped[mark].MatchString(digits) {
		return 0, false
	}
	var b strings.Builder
	for i := 0; i < len(digits); i++ {
		switch c := digits[i]; {
		case c == mark:
			b.WriteByte('.')
		case c >= '0' && c <= '9' || c == 'e' || c == 'E' || i > 0 && (c == '-' || c == '+') && (digits[i-1] == 'e' || digits[i-1] == 'E'):
			b.WriteByte(c)
		}
	}
	f, err := strconv.ParseFloat(b.String(), 64)
	if err != nil || math.IsInf(f, 0) {
		return 0, false
	}
	if negative {
		f = -f
	}
	return f, true
}

// Numbers reads every value of a column as a number, or reports that one of
// them is not. Empty cells are nil.
func (r Reader) Numbers(values []string) ([]any, bool) {
	mark := byte('.')
	if r.DecimalComma {
		mark = ','
	}
	for _, v := range values {
		if d, _ := amount(v); marks(d) != 0 {
			mark = marks(d)
			break
		}
	}
	out := each(values, func(v string) (any, bool) {
		d, neg := amount(v)
		return pair(number(d, neg, mark))
	})
	return out, out != nil
}

func pair(f float64, ok bool) (any, bool) { return f, ok }

// ParseNumber reads one number on its own. A mark that comes once is the
// decimal one, whichever it is: "5,41", "5.41", "1.234,50", "1,234.50".
func ParseNumber(s string) (float64, bool) {
	d, neg := amount(s)
	mark := marks(d)
	if mark == 0 {
		mark = '.'
		if strings.Contains(d, ",") {
			mark = ','
		}
	}
	return number(d, neg, mark)
}

// ---- dates ----

var (
	iso     = []string{"2006-01-02", "2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006/01/02", "2006/01/02 15:04", "2006/01/02 15:04:05"}
	slashed = regexp.MustCompile(`^(\d{1,2})[/.-](\d{1,2})[/.-](\d{4})((?:[ T]|, ?)(\d{1,2}):(\d{2})(?::(\d{2}))?( ?[AaPp][Mm])?)?$`)
)

// tellsDays reports whether the days and months of a column can be told apart.
// 01/02/2026 may be either; a value with a number above 12 tells, and so does
// a file that writes numbers with a decimal comma (its country puts the day
// first).
func (r Reader) tellsDays(values []string) bool {
	if r.DecimalComma {
		return true
	}
	some := false
	for _, v := range values {
		m := slashed.FindStringSubmatch(strings.TrimSpace(v))
		if m == nil {
			continue
		}
		some = true
		if atoi(m[1]) > 12 || atoi(m[2]) > 12 || strings.Contains(m[0][:6], ".") {
			return true
		}
	}
	return !some
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// Dates reads every value of a column as a date, or reports that one of them
// is not. A column whose times are all midnight holds days.
func (r Reader) Dates(values []string) ([]any, bool) {
	monthFirst := false
	for _, v := range values {
		if m := slashed.FindStringSubmatch(strings.TrimSpace(v)); m != nil && atoi(m[2]) > 12 {
			monthFirst = true
		}
	}
	zone := r.Zone
	if zone == nil {
		zone = time.UTC
	}
	days := true
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			if t, moment, ok := parseDate(v, monthFirst, zone); ok && moment {
				h, m, s := t.Clock()
				days = days && !strings.ContainsAny(v[10:], "Z+-") && h == 0 && m == 0 && s == 0
			}
		}
	}
	out := each(values, func(v string) (any, bool) {
		t, moment, ok := parseDate(v, monthFirst, zone)
		if !ok {
			return nil, false
		}
		if days || !moment {
			return t.Format("2006-01-02"), true
		}
		return t.Format(time.RFC3339Nano), true
	})
	return out, out != nil
}

// parseDate reads a date; moment tells that it has a time of day.
func parseDate(v string, monthFirst bool, zone *time.Location) (t time.Time, moment, ok bool) {
	if t, err := time.Parse(time.RFC3339Nano, strings.Replace(v, " ", "T", 1)); err == nil {
		return t, true, true
	}
	for _, l := range iso {
		if t, err := time.ParseInLocation(l, v, zone); err == nil {
			return t, len(l) > 10, true
		}
	}
	m := slashed.FindStringSubmatch(v)
	if m == nil {
		return t, false, false
	}
	day, month, year, hour, minute, second := atoi(m[1]), atoi(m[2]), atoi(m[3]), atoi(m[5]), atoi(m[6]), atoi(m[7])
	if monthFirst {
		day, month = month, day
	}
	if half := strings.ToLower(strings.TrimSpace(m[8])); half != "" {
		if hour < 1 || hour > 12 {
			return t, false, false
		}
		hour %= 12
		if half == "pm" {
			hour += 12
		}
	}
	t = time.Date(year, time.Month(month), day, hour, minute, second, 0, zone)
	// A day or an hour that does not exist (31/02) would become another one.
	real := month >= 1 && month <= 12 && t.Day() == day && hour < 24 && minute < 60 && second < 60
	return t, m[4] != "", real
}
