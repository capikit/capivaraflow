package ctl

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/sheet"
)

// dayWord is a date a scenario's tables write by its distance from today.
var dayWord = regexp.MustCompile(`\b(today|month)(?:-(\d+)(?:\.\.(\d+))?)?\b`)

// withDays writes the dates of a scenario's table: today, today-3, month (the
// first day of this month) and month-1. today-0..20 repeats its line, once for
// each of those days. The first line names the columns and stays as it is.
func withDays(text string, now time.Time) string {
	var out []string
	for at, line := range strings.Split(text, "\n") {
		m := dayWord.FindStringSubmatch(line)
		if at == 0 || m == nil {
			out = append(out, line)
			continue
		}
		from, to := 0, 0
		if m[3] != "" {
			from, _ = strconv.Atoi(m[2])
			to, _ = strconv.Atoi(m[3])
		}
		for day := from; day <= min(to, from+366); day++ {
			out = append(out, dayWord.ReplaceAllStringFunc(line, func(w string) string {
				p := dayWord.FindStringSubmatch(w)
				back, _ := strconv.Atoi(p[2])
				if p[3] != "" {
					back = day
				}
				if p[1] == "month" {
					return time.Date(now.Year(), now.Month()-time.Month(back), 1, 0, 0, 0, 0, now.Location()).Format(time.DateOnly)
				}
				return now.AddDate(0, 0, -back).Format(time.DateOnly)
			}))
		}
	}
	return strings.Join(out, "\n")
}

var numbers = regexp.MustCompile(`-?\d[\d.,]*`)

// number reads a value as a number, however it is written: 1234.5 and
// "R$ 1.234,50" are the same.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case float64:
		return n, true
	case string:
		return sheet.ParseNumber(strings.TrimRight(n, ".,"))
	}
	return 0, false
}

func same(a, b float64) bool { return math.Abs(a-b) < 0.005 }

// says reports whether a text holds what is wanted: a number, whatever way it
// is written, or words, whatever their capitals and accents. "a|b" is either.
func says(text string, want any) bool {
	for _, w := range strings.Split(fmt.Sprint(want), "|") {
		w = strings.TrimSpace(w)
		n, isNumber := number(w)
		if !isNumber {
			if strings.Contains(domain.Fold(text), domain.Fold(w)) {
				return true
			}
			continue
		}
		for _, found := range numbers.FindAllString(text, -1) {
			if v, ok := number(found); ok && same(v, n) {
				return true
			}
		}
	}
	return false
}

// is reports whether a cell of a table holds the value wanted.
func is(cell, want any) bool {
	if cell == nil {
		return want == nil
	}
	if n, ok := number(want); ok {
		v, isNumber := number(cell)
		return isNumber && same(v, n)
	}
	return says(fmt.Sprint(cell), want)
}

// holdsRow reports whether a row has every value wanted, each in a column of
// its own, whatever the columns are called.
func holdsRow(row map[string]any, want []any) bool {
	if len(want) == 0 {
		return true
	}
	for name, cell := range row {
		if name == "id" || name == "created_at" || name == "updated_at" || !is(cell, want[0]) {
			continue
		}
		rest := make(map[string]any, len(row))
		for k, v := range row {
			if k != name {
				rest[k] = v
			}
		}
		if holdsRow(rest, want[1:]) {
			return true
		}
	}
	return false
}

// inWords writes values for a person: [Ana, 15000, 850].
func inWords(v any) string {
	list, ok := v.([]any)
	if !ok {
		b, _ := json.Marshal(v)
		return short(string(b))
	}
	said := make([]string, len(list))
	for i, x := range list {
		said[i] = fmt.Sprint(x)
	}
	return "[" + strings.Join(said, ", ") + "]"
}

// short keeps a message on a line or two.
func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}
