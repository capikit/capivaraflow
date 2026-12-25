package userdata

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// A period begins at midnight on somebody's clock. A row whose date is a day
// with no time belongs to the period its day is in, a row with a moment to the
// one the moment is in, to the fraction of a second.
func TestDatesInAPeriod(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	if _, err := s.CreateTable(ctx, "w", "sales", []Column{{"day", Date}, {"at", Date}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Insert(ctx, "w", "sales", []map[string]any{
		{"day": "2026-11-30", "at": "2026-11-30T23:59:59.9-03:00"},
		{"day": "2026-12-01", "at": "2026-12-01T00:00:00.4-03:00"},
		{"day": "31/12/2026", "at": "2026-12-31T23:59:59-03:00"},
		{"day": "2027-01-01", "at": "2027-01-01T00:00:00-03:00"},
		{"at": "2027-01-01T02:00:00Z"}, // still December in São Paulo; no day
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ filter, want string }{
		{"day gte 2026-12-01T00:00:00-03:00", "2 3 4"},
		{"day lt 2027-01-01T00:00:00-03:00", "1 2 3"},
		{"day lte 2026-12-31T18:00:00-03:00", "1 2 3"},
		{"day gt 2026-12-31T00:00:00-03:00", "4"},
		{"day gte 2026-12-01T00:00:00+09:00", "2 3 4"},
		{"day gte 2026-12-01", "2 3 4"},
		{"day lt 2026-12-01", "1"},
		{"day eq 2026-12-31", "3"},
		{"day ne 2026-12-31", "1 2 4 5"},
		{"at gte 2026-12-01T00:00:00-03:00", "2 3 4 5"},
		{"at gt 2026-12-01T03:00:00Z", "2 3 4 5"},
		{"at lt 2027-01-01T00:00:00-03:00", "1 2 3 5"},
		{"at lte 2026-11-30T23:59:59.9-03:00", "1"},
		{"at lte 2026-12-01T03:00:00Z", "1"},
		{"created_at gte 2026-01-01T00:00:00-03:00", "1 2 3 4 5"},
	} {
		f := strings.Fields(c.filter)
		rows, _, err := s.Select(ctx, "w", "sales", Query{Where: []Filter{{Column: f[0], Op: f[1], Value: f[2]}}, Sort: []Sort{{Column: "id"}}})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range rows {
			ids = append(ids, fmt.Sprint(r["id"]))
		}
		if got := strings.Join(ids, " "); got != c.want {
			t.Errorf("%s: rows %s, want %s", c.filter, got, c.want)
		}
	}
}
