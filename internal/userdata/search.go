package userdata

import (
	"database/sql/driver"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"modernc.org/sqlite"
)

// Finding a word in the rows, as people write it: "joao" finds "João".

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("plain", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if s, ok := args[0].(string); ok {
			return plain(s), nil
		}
		return args[0], nil
	})
}

// plain is a text without accents and in lower case.
func plain(s string) string {
	s = strings.ToLower(s)
	if !strings.ContainsFunc(s, func(r rune) bool { return r > unicode.MaxASCII }) {
		return s // most cells
	}
	if out, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), s); err == nil {
		return out
	}
	return s
}

// matching is the condition of a query: its filters and the words searched
// for, each of them in some column of the row (its number is one).
func (t Table) matching(q Query) (string, []any, error) {
	cond, args, err := t.where(q.Where)
	if err != nil {
		return "", nil, err
	}
	for _, word := range strings.Fields(plain(q.Search)) {
		in := []string{`CAST("id" AS TEXT) = ?`}
		args = append(args, word)
		for _, c := range t.Columns {
			if c.Type == Boolean {
				continue
			}
			in = append(in, "instr(plain(CAST("+quote(c.Name)+" AS TEXT)), ?) > 0")
			args = append(args, word)
		}
		if cond == "" {
			cond = " WHERE "
		} else {
			cond += " AND "
		}
		cond += "(" + strings.Join(in, " OR ") + ")"
	}
	return cond, args, nil
}
