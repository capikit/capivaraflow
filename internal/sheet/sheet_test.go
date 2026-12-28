package sheet

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSeparator(t *testing.T) {
	for text, want := range map[string]rune{
		"day,seller,amount\n1;2;3":            ',',
		"\ufeffdia;vendedor;valor\n":          ';',
		"day\tseller\tamount":                 '\t',
		"\n\r\ndia;valor, em reais;obs\n1;2":  ';',
		`"a;b;c",d` + "\n":                    ',',
		"\"two\nlines;of;a;name\",x\n1;2;3;4": ',',
		"alone\n1;2":                          ',',
		"":                                    ',',
	} {
		if got := Separator(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestSafe(t *testing.T) {
	for _, s := range []string{"=1+1", "+55", "-5", "@x", "\tx", "plain", "", "'"} {
		if safe := Safe(s); Unsafe(safe) != s || (s != "" && strings.ContainsRune("=+-@\t", rune(safe[0]))) {
			t.Errorf("%q became %q and came back as %q", s, safe, Unsafe(safe))
		}
	}
}

// A column is what all of its values are, and stays as written otherwise.
func TestColumn(t *testing.T) {
	sp, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	world, brazil := Reader{}, Reader{DecimalComma: true, Zone: sp}
	for _, c := range []struct {
		r      Reader
		values string // apart by |
		want   string
	}{
		{world, "4200|3100.50||980", "number 4200 3100.5 <nil> 980"},
		{world, "1,234.50|12", "number 1234.5 12"},
		{world, "1,234|2,500", "number 1234 2500"},
		{world, "1.234|2.500", "number 1.234 2.5"},
		{world, "1.234|2.500,10", "number 1234 2500.1"},
		{world, "1.234.567|1.500", "number 1.234567e+06 1500"},
		{world, "0.125|1.250", "number 0.125 1.25"},
		{brazil, "1.234|2.500", "number 1234 2500"},
		{brazil, "1.5|2.500", "number 1.5 2.5"},
		{brazil, "R$ 1.234,56|-R$ 10,00|R$ -3", "number 1234.56 -10 -3"},
		{brazil, "1 234,5|12\u00a0000", "number 1234.5 12000"},
		{world, "$5|$1,000.25|10 €", "number 5 1000.25 10"},
		{world, "1e3|2.5E-1", "number 1000 0.25"},
		{world, "−5|+7", "number -5 7"},
		{world, "0|0.5|-0.5", "number 0 0.5 -0.5"},
		// What only looks like a number keeps every digit.
		{world, "007|12", "text 007 12"},
		{world, "11999990000|11988887777", "text 11999990000 11988887777"},
		{world, "12%|13%", "text 12% 13%"},
		{world, "1,23,4|1", "text 1,23,4 1"},
		{world, "NaN|1", "text NaN 1"},
		{world, "Infinity", "text Infinity"},
		{world, "0x10", "text 0x10"},
		{world, "12|a dozen", "text 12 a dozen"},
		{world, "R$ $5", "text R$ $5"},
		{world, "-", "text -"},
		{world, "|", "text  "},
		{world, " two spaces |x", "text  two spaces  x"},
		{world, "true|FALSE||True", "boolean true false <nil> true"},
		{world, "Yes|no", "boolean true false"},
		{brazil, "Sim|não||NAO", "boolean true false <nil> false"},
		{brazil, "Sí|no", "boolean true false"},
		// Letters and digits alone may be something else.
		{brazil, "S|N", "text S N"},
		{world, "yes|maybe", "text yes maybe"},
		{world, "2026-12-01|2026-12-03", "date 2026-12-01 2026-12-03"},
		{brazil, "2026-12-01 00:00:00|2026-12-03 00:00", "date 2026-12-01 2026-12-03"},
		{brazil, "2026-12-01 00:00|2026-12-03 14:30|2026-12-04", "date 2026-12-01T00:00:00-03:00 2026-12-03T14:30:00-03:00 2026-12-04"},
		{world, "2026-12-01T14:30|2026-12-01 15:00:01", "date 2026-12-01T14:30:00Z 2026-12-01T15:00:01Z"},
		{brazil, "2026-12-01T10:00:00.5Z|2026-12-01 10:00:00+09:00", "date 2026-12-01T10:00:00.5Z 2026-12-01T10:00:00+09:00"},
		{world, "2026-12-01T00:00:00Z", "date 2026-12-01T00:00:00Z"},
		// The day or the month first: a number above 12 tells.
		{world, "01/12/2026|25/12/2026", "date 2026-12-01 2026-12-25"},
		{world, "12/1/2026|12/25/2026 1:05 PM|12/26/2026, 12:10 am", "date 2026-12-01 2026-12-25T13:05:00Z 2026-12-26T00:10:00Z"},
		{world, "01/02/2026|03/04/2026", "text 01/02/2026 03/04/2026"},
		{brazil, "01/02/2026|03/04/2026 8:15", "date 2026-02-01 2026-04-03T08:15:00-03:00"},
		{world, "01.02.2026", "date 2026-02-01"},
		{world, "13/01/2026|01/13/2026", "text 13/01/2026 01/13/2026"},
		{brazil, "31/02/2026", "text 31/02/2026"},
		{brazil, "01/02/2026 25:00", "text 01/02/2026 25:00"},
		{brazil, "01/02/2026 13:00 PM", "text 01/02/2026 13:00 PM"},
		{brazil, "10/11", "text 10/11"},
	} {
		kind, got := c.r.Column(strings.Split(c.values, "|"))
		if s := string(kind) + " " + strings.TrimSuffix(fmt.Sprintln(got...), "\n"); s != c.want {
			t.Errorf("%q:\n got %q\nwant %q", c.values, s, c.want)
		}
	}
	// A column known to hold dates: the day comes first when nothing tells.
	if got, ok := world.Dates([]string{"01/02/2026"}); !ok || got[0] != "2026-02-01" {
		t.Errorf("%v %v", got, ok)
	}
	if _, ok := world.Dates([]string{"soon"}); ok {
		t.Error("soon is a date")
	}
}

// A number on its own: a mark that comes once is the decimal one.
func TestParseNumber(t *testing.T) {
	for s, want := range map[string]float64{"5,41": 5.41, "5.41": 5.41, "1.234": 1.234, "1,234": 1.234, "1.234,50": 1234.5, "1,234.50": 1234.5,
		" R$ 1.234.567,8 ": 1234567.8, "007": 7, "-3": -3, "5.": 5, ".5": 0.5, "1e2": 100, "1'234": 1234} {
		if got, ok := ParseNumber(s); !ok || got != want {
			t.Errorf("%q = %v %v, want %v", s, got, ok, want)
		}
	}
	for _, s := range []string{"", "inf", "NaN", "1e999", "0x1p-2", "1_000", "12 34", "--1", "ten", "1,2,3"} {
		if got, ok := ParseNumber(s); ok {
			t.Errorf("%q = %v", s, got)
		}
	}
}
