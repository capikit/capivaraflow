package userdata

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/sheet"
)

// MaxImport bounds the size of an imported file.
const MaxImport = 20 << 20

// Import is how a file is read into a table.
type Import struct {
	// Create makes the table when it does not exist, At in its project.
	Create bool
	At     Place
	// Types are the types of new columns whose values would tell another one.
	Types map[string]ColumnType
	// Zone is the clock that times written without a time zone are on.
	Zone *time.Location
}

// Imported is what an import did.
type Imported struct {
	Rows    int      `json:"imported"`
	Columns []Column `json:"columns,omitempty"` // the ones it added
}

// RowError says which of the rows given cannot be written (from 1).
type RowError struct {
	Row int
	Err error
}

func (e *RowError) Error() string { return fmt.Sprintf("row %d: %v", e.Row, e.Err) }
func (e *RowError) Unwrap() error { return e.Err }

// ImportCSV adds the lines of a CSV file as rows; the first line names the
// columns. A column the table lacks is added with the type all its values
// have: numbers, dates, yes and no as each country writes them, text
// otherwise. Nothing is written when a line does not fit.
func (s *Store) ImportCSV(ctx context.Context, ws, name string, r io.Reader, o Import) (Imported, error) {
	var out Imported
	data, err := io.ReadAll(io.LimitReader(r, MaxImport+1))
	if err != nil {
		return out, err
	}
	if len(data) > MaxImport {
		return out, fmt.Errorf("the file is larger than %d MB", MaxImport>>20)
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff")) // spreadsheet programs write it first
	sep := sheet.Separator(string(data))
	cr := csv.NewReader(bytes.NewReader(data))
	cr.Comma, cr.FieldsPerRecord = sep, -1
	head, err := cr.Read()
	if err != nil {
		return out, fmt.Errorf("read CSV header: %w", err)
	}
	names := columnNames(head)
	cells := make([][]string, len(names)) // by column
	var lines []int
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, fmt.Errorf("read CSV: %w", err)
		}
		line, _ := cr.FieldPos(0)
		lines = append(lines, line)
		for i := range names {
			v := ""
			if i < len(rec) {
				v = sheet.Unsafe(rec[i])
			}
			cells[i] = append(cells[i], v)
		}
	}
	for n, typ := range o.Types {
		if !slices.Contains(names, n) {
			return out, fmt.Errorf("the file has no column %q (it has: %s)", n, strings.Join(slices.DeleteFunc(slices.Clone(names), func(s string) bool { return s == "" }), ", "))
		}
		if !validType(typ) {
			return out, fmt.Errorf("unknown column type %q (use text, number, boolean, date or json)", typ)
		}
	}

	t, err := s.GetTable(ctx, ws, name)
	missing := errors.Is(err, ErrNotFound) && o.Create
	if err != nil && !missing {
		return out, err
	}
	rows := make([]map[string]any, len(lines))
	for i := range rows {
		rows[i] = map[string]any{}
	}
	read := sheet.Reader{DecimalComma: sep == ';', Zone: o.Zone}
	for i, n := range names {
		if n == "" || isSystem(n) {
			continue
		}
		col, known := t.column(n)
		if !known {
			kind, _ := read.Column(cells[i])
			if col = (Column{Name: n, Type: ColumnType(kind)}); o.Types[n] != "" {
				col.Type = o.Types[n]
			}
			out.Columns = append(out.Columns, col)
		}
		for j, v := range typed(read, col.Type, cells[i]) {
			rows[j][n] = v
		}
	}
	// Checked before anything changes: a file that does not fit leaves no
	// table or column behind.
	whole := t
	whole.Columns = append(slices.Clone(t.Columns), out.Columns...)
	for i, row := range rows {
		if _, _, err := whole.values(row); err != nil {
			return Imported{}, fmt.Errorf("line %d: %w", lines[i], err)
		}
	}
	switch {
	case missing:
		_, err = s.CreateTableAt(ctx, ws, name, out.Columns, o.At)
	case len(out.Columns) > 0:
		_, err = s.AlterTable(ctx, ws, name, Change{Add: out.Columns})
	default:
		err = nil
	}
	if err != nil {
		return Imported{}, err
	}
	got, err := s.Insert(ctx, ws, name, rows)
	if err != nil {
		return Imported{}, err
	}
	out.Rows = len(got)
	return out, nil
}

// typed are the values of a column as its type. When they do not all fit they
// stay as written, for the table to say which one is wrong.
func typed(r sheet.Reader, typ ColumnType, cells []string) []any {
	var vals []any
	ok := false
	switch typ {
	case Number:
		vals, ok = r.Numbers(cells)
	case Date:
		vals, ok = r.Dates(cells)
	}
	if ok {
		return vals
	}
	vals = make([]any, len(cells))
	for i, c := range cells {
		if c != "" || typ == Text {
			vals[i] = c
		}
	}
	return vals
}

// columnNames turns the first line of a file into names of columns ("Valor
// (R$)" is valor_r). Two that would be the same are told apart by a number; one
// with no name at all is left out.
func columnNames(head []string) []string {
	out := make([]string, len(head))
	for i, h := range head {
		h = strings.TrimSpace(h)
		if ValidName(h) != nil {
			h = Slug(h)
		}
		name := h
		for n := 2; name != "" && slices.Contains(out[:i], name); n++ {
			end := "_" + strconv.Itoa(n)
			name = h[:min(len(h), 63-len(end))] + end
		}
		out[i] = name
	}
	return out
}
