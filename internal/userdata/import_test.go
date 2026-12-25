package userdata

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func imported(t *testing.T, s *Store, table string) (string, string) {
	t.Helper()
	tb, err := s.GetTable(context.Background(), "w", table)
	if err != nil {
		t.Fatal(err)
	}
	var cols, rows []string
	for _, c := range tb.Columns {
		cols = append(cols, c.Name+":"+string(c.Type))
	}
	got, _, err := s.Select(context.Background(), "w", table, Query{Sort: []Sort{{Column: "id"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got {
		var cells []string
		for _, c := range tb.Columns {
			cells = append(cells, fmt.Sprint(r[c.Name]))
		}
		rows = append(rows, strings.Join(cells, " "))
	}
	return strings.Join(cols, " "), strings.Join(rows, " | ")
}

// A spreadsheet comes in as its country writes it, and its columns can be
// added up and compared at once.
func TestImportReadsWhatTheColumnsHold(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	sp, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	brazil := "\ufeffData;Vendedor;Valor (R$);C\u00f3digo;Pago;Hora;Valor (R$);\r\n" +
		"01/12/2026;Ana;4.200,00;007;true;01/12/2026 10:15;1;\r\n" +
		"05/12/2026;Bruno;R$ 980,5;012;false;;2;\r\n"
	got, err := s.ImportCSV(ctx, "w", "vendas", strings.NewReader(brazil), Import{Create: true, Zone: sp})
	if err != nil || got.Rows != 2 || len(got.Columns) != 7 {
		t.Fatalf("%+v %v", got, err)
	}
	cols, rows := imported(t, s, "vendas")
	if want := "data:date vendedor:text valor_r:number codigo:text pago:boolean hora:date valor_r_2:number"; cols != want {
		t.Errorf("columns %s", cols)
	}
	if want := "2026-12-01T00:00:00Z Ana 4200 007 true 2026-12-01T13:15:00Z 1 | 2026-12-05T00:00:00Z Bruno 980.5 012 false <nil> 2"; rows != want {
		t.Errorf("rows %s", rows)
	}

	// Into the table it made: the columns it has keep their types, however
	// this file writes them, and only the new one is told.
	more := "data,valor_r,nota\n2026-12-09,\"1,200.75\",'=1+1\n"
	if got, err = s.ImportCSV(ctx, "w", "vendas", strings.NewReader(more), Import{}); err != nil || got.Rows != 1 || len(got.Columns) != 1 || got.Columns[0] != (Column{"nota", Text}) {
		t.Fatalf("%+v %v", got, err)
	}
	if _, rows = imported(t, s, "vendas"); !strings.HasSuffix(rows, "| 2026-12-09T00:00:00Z <nil> 1200.75 <nil> <nil> <nil> <nil> =1+1") {
		t.Errorf("rows %s", rows)
	}

	// A type said by the person wins.
	if _, err = s.ImportCSV(ctx, "w", "codes", strings.NewReader("code,at\n12,2026-01-02\n"), Import{Create: true, Types: map[string]ColumnType{"code": Text}}); err != nil {
		t.Fatal(err)
	}
	if cols, rows = imported(t, s, "codes"); cols != "code:text at:date" || rows != "12 2026-01-02T00:00:00Z" {
		t.Errorf("%s: %s", cols, rows)
	}
}

// A file that does not fit says where, and leaves nothing behind.
func TestImportThatDoesNotFit(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	if _, err := s.CreateTable(ctx, "w", "prices", []Column{{"coin", Text}, {"price", Number}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		table, file, want string
		o                 Import
	}{
		{"prices", "coin,price,seen\nUSD,5.4,2026-01-01\nEUR,dear,2026-01-02\n", `line 3: column price: "dear" is not a number`, Import{}},
		{"prices", "coin,price\n\"two\nlines\",5\nEUR,Infinity\n", `line 4: column price: "Infinity" is not a number`, Import{}},
		{"nowhere", "a\n1\n", "not found", Import{}},
		{"fresh", "a,b\n1,x\n", `line 2: column b: "x" is not a date`, Import{Create: true, Types: map[string]ColumnType{"b": Date}}},
		{"fresh", "a\n1\n", `the file has no column "b" (it has: a)`, Import{Create: true, Types: map[string]ColumnType{"b": Text}}},
		{"fresh", "a\n1\n", `unknown column type "colour"`, Import{Create: true, Types: map[string]ColumnType{"a": "colour"}}},
		{"fresh", "", "read CSV header", Import{Create: true}},
		{"fresh", "a,b\n\"1,2\n", "read CSV", Import{Create: true}},
		{"fresh", "a\n" + strings.Repeat("x", MaxImport), "larger than 20 MB", Import{Create: true}},
	} {
		if _, err := s.ImportCSV(ctx, "w", c.table, strings.NewReader(c.file), c.o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %s", c.table, err, c.want)
		}
	}
	if cols, rows := imported(t, s, "prices"); cols != "coin:text price:number" || rows != "" {
		t.Errorf("left behind: %s: %s", cols, rows)
	}
	if _, err := s.GetTable(ctx, "w", "fresh"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a table was left behind: %v", err)
	}
}

// A number no program can write down is refused, whoever sends it: a table
// that held one could not be read again.
func TestNumbersThatAreNone(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	if _, err := s.CreateTable(ctx, "w", "n", []Column{{"n", Number}}); err != nil {
		t.Fatal(err)
	}
	for _, v := range []any{math.Inf(1), math.NaN(), float32(math.Inf(-1)), "inf", "NaN"} {
		if _, err := s.Insert(ctx, "w", "n", []map[string]any{{"n": v}}); err == nil || !strings.Contains(err.Error(), "is not a number") {
			t.Errorf("%v: %v", v, err)
		}
	}
	var row *RowError
	if _, err := s.Insert(ctx, "w", "n", []map[string]any{{"n": "1.234,5"}, {"n": "x"}}); !errors.As(err, &row) || row.Row != 2 || err.Error() != `row 2: column n: "x" is not a number` {
		t.Errorf("%v", err)
	}
}
