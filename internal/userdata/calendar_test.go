package userdata

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func zoneOf(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// Rows are grouped by the day, the week, the month or the year their date is
// in on the reader's calendar. A date with no time is that day everywhere.
func TestAggregateOver(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	if _, err := s.CreateTable(ctx, "w", "orders", []Column{{"day", Date}, {"at", Date}, {"written", Text}, {"total", Number}, {"city", Text}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Insert(ctx, "w", "orders", []map[string]any{
		{"day": "2026-11-30", "at": "2026-12-01T01:30:00Z", "written": "30/11/2026", "total": 10, "city": "Porto"}, // still November in São Paulo
		{"day": "2026-12-01", "at": "2026-12-01T12:00:00Z", "written": "2026-12-01", "total": 20, "city": "Lima"},
		{"day": "2026-12-01", "at": "2026-12-01T18:00:00Z", "written": "2026-12-01T18:00:00Z", "total": 30, "city": "Porto"},
		{"day": "2026-12-07", "at": "2026-12-08T02:00:00Z", "written": "to be agreed", "total": 40, "city": "Lima"},
		{"day": "2027-01-02", "at": "2027-01-02T12:00:00Z", "total": 50, "city": "Lima"},
		{"total": 5},
	}); err != nil {
		t.Fatal(err)
	}
	br := zoneOf(t, "America/Sao_Paulo")
	for _, c := range []struct {
		column, unit, series string
		zone                 *time.Location
		want                 string
	}{
		{"day", "day", "", br, "-=5 2026-11-30=10 2026-12-01=50 2026-12-07=40 2027-01-02=50"},
		{"at", "day", "", br, "-=5 2026-11-30=10 2026-12-01=50 2026-12-07=40 2027-01-02=50"},
		{"at", "day", "", time.UTC, "-=5 2026-12-01=60 2026-12-08=40 2027-01-02=50"},
		{"at", "week", "", br, "-=5 2026-11-30=60 2026-12-07=40 2026-12-28=50"},
		{"at", "month", "", br, "-=5 2026-11-01=10 2026-12-01=90 2027-01-01=50"},
		{"day", "year", "", br, "-=5 2026-01-01=100 2027-01-01=50"},
		{"written", "month", "", br, "-=95 2026-11-01=10 2026-12-01=50"},
		{"day", "month", "city", br, "- <nil>=5 2026-11-01 Porto=10 2026-12-01 Lima=60 2026-12-01 Porto=30 2027-01-01 Lima=50"},
	} {
		got, err := s.AggregateOver(ctx, "w", "orders", "sum", "total", Over{c.column, c.unit, c.zone}, c.series, nil)
		if err != nil {
			t.Fatal(err)
		}
		var said []string
		for _, g := range got {
			day := "-"
			if text, ok := g["group"].(string); ok {
				day = strings.TrimSuffix(text, "T00:00:00Z")
			}
			if c.series != "" {
				day += " " + fmt.Sprint(g["series"])
			}
			said = append(said, fmt.Sprintf("%s=%v", day, g["value"]))
		}
		if have := strings.Join(said, " "); have != c.want {
			t.Errorf("%s by %s%s in %s:\n%s, want\n%s", c.column, c.unit, c.series, c.zone, have, c.want)
		}
	}

	only := []Filter{{Column: "city", Op: "eq", Value: "Porto"}}
	for _, c := range []struct {
		column string
		texts  bool
		where  []Filter
		want   string
	}{
		{"at", false, nil, "2026-11-30 2027-01-02 true"},
		{"day", false, only, "2026-11-30 2026-12-01 true"},
		{"written", true, nil, "2026-11-30 2026-12-01 true"},
		{"written", false, nil, "0001-01-01 0001-01-01 false"},
		{"city", true, nil, "0001-01-01 0001-01-01 false"},
		{"total", true, nil, "0001-01-01 0001-01-01 false"},
		{"at", false, []Filter{{Column: "city", Op: "eq", Value: "Oslo"}}, "0001-01-01 0001-01-01 false"},
	} {
		first, last, ok, err := s.Days(ctx, "w", "orders", c.column, c.texts, c.where, br)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(first.Format(time.DateOnly), " ", last.Format(time.DateOnly), " ", ok); got != c.want {
			t.Errorf("the days of %s: %s, want %s", c.column, got, c.want)
		}
	}

	for _, c := range []struct {
		table, fn, column string
		over              Over
		series, want      string
	}{
		{"orders", "sum", "total", Over{"day", "hour", br}, "", `not by "hour"`},
		{"orders", "sum", "total", Over{"when", "day", br}, "", `no column "when"`},
		{"orders", "sum", "total", Over{"total", "day", br}, "", "holds no dates"},
		{"orders", "sum", "price", Over{"day", "day", br}, "", `no column "price"`},
		{"orders", "median", "total", Over{"day", "day", br}, "", `unknown aggregate "median"`},
		{"orders", "sum", "total", Over{"day", "day", br}, "town", `no column "town"`},
		{"gone", "count", "", Over{"day", "day", br}, "", "not found"},
	} {
		if _, err := s.AggregateOver(ctx, "w", c.table, c.fn, c.column, c.over, c.series, nil); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %s", c.over, err, c.want)
		}
	}
	bad := []Filter{{Column: "nope", Op: "eq", Value: 1}}
	if _, err := s.AggregateOver(ctx, "w", "orders", "count", "", Over{"day", "day", br}, "", bad); err == nil {
		t.Error("a condition on a column that is not there was taken")
	}
	if _, _, _, err := s.Days(ctx, "w", "orders", "day", false, bad, br); err == nil {
		t.Error("the days of a condition on a column that is not there")
	}
	if _, _, _, err := s.Days(ctx, "w", "gone", "day", false, nil, br); err == nil {
		t.Error("the days of a table that is not there")
	}
}

// More periods than a chart can hold are the latest ones, whatever the series.
func TestAggregateOverKeepsTheLatest(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	defer s.Close()
	first := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	var rows []map[string]any
	for i := range MaxPeriods + 30 {
		day := first.AddDate(0, 0, i).Format(time.DateOnly)
		rows = append(rows, map[string]any{"day": day, "kind": "a"}, map[string]any{"day": day, "kind": "b"})
	}
	if _, err := s.EnsureTable(ctx, "w", "visits", rows, true, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Insert(ctx, "w", "visits", rows); err != nil {
		t.Fatal(err)
	}
	for series, each := range map[string]int{"": 1, "kind": 2} {
		got, err := s.AggregateOver(ctx, "w", "visits", "count", "", Over{"day", "day", time.UTC}, series, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != MaxPeriods*each {
			t.Fatalf("series %q: %d groups", series, len(got))
		}
		if from, to := got[0]["group"], got[len(got)-1]["group"]; from != "2025-01-31T00:00:00Z" || to != "2026-03-06T00:00:00Z" {
			t.Errorf("series %q: from %v to %v", series, from, to)
		}
	}
}

func TestUnitThatReads(t *testing.T) {
	day := func(s string) time.Time {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, c := range [][3]string{
		{"2026-12-10", "2026-12-10", "day"},
		{"2026-10-29", "2026-12-29", "day"},
		{"2026-10-28", "2026-12-29", "month"},
		{"2021-12-29", "2026-12-29", "month"},
		{"2021-12-28", "2026-12-29", "year"},
	} {
		if got := UnitThatReads(day(c[0]), day(c[1])); got != c[2] {
			t.Errorf("from %s to %s: %s, want %s", c[0], c[1], got, c[2])
		}
	}
}

func TestFillPeriods(t *testing.T) {
	at := func(days ...string) []map[string]any {
		var out []map[string]any
		for _, d := range days {
			var g any
			if d != "" {
				g = d + "T00:00:00Z"
			}
			out = append(out, map[string]any{"group": g})
		}
		return out
	}
	for _, c := range []struct {
		unit string
		have []map[string]any
		want string
	}{
		{"day", at("", "2026-12-30", "2027-01-02"), "2026-12-31 2027-01-01"},
		{"week", at("2026-12-07", "2026-12-28"), "2026-12-14 2026-12-21"},
		{"month", at("2026-11-01", "2027-02-01"), "2026-12-01 2027-01-01"},
		{"year", at("2023-01-01", "2023-01-01", "2026-01-01"), "2024-01-01 2025-01-01"},
		{"day", at("2026-12-30"), ""},
		{"day", at(""), ""},
		{"day", nil, ""},
		{"day", at("2020-01-01", "2026-12-30"), ""}, // more than fit: only those with rows
	} {
		var got []string
		for _, d := range FillPeriods(c.have, c.unit) {
			got = append(got, strings.TrimSuffix(d, "T00:00:00Z"))
		}
		if want := strings.Fields(c.want); !slices.Equal(got, want) {
			t.Errorf("by %s: %v, want %v", c.unit, got, want)
		}
	}
}
