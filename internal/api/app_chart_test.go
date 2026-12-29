package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

// said is a chart's answer in one line: its period, then each point.
func said(t *testing.T, raw string) string {
	t.Helper()
	var d struct {
		By     string           `json:"by"`
		None   any              `json:"none"`
		Points []map[string]any `json:"points"`
	}
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	out := []string{d.By + ":"}
	for _, pt := range d.Points {
		x := "-"
		if text, ok := pt["x"].(string); ok {
			x = strings.TrimSuffix(text, "T00:00:00Z")
		}
		y := "none"
		if pt["y"] != nil {
			y = fmt.Sprint(pt["y"])
		}
		if s, ok := pt["s"]; ok {
			x += " " + fmt.Sprint(s)
		}
		out = append(out, x+"="+y)
	}
	return strings.Join(out, " ")
}

// A chart whose axis is a date has a point for each day, week, month or year,
// on the calendar of whoever looks at it: what its author chose, or what suits
// the rows. What was not combined stays as it is.
func TestChartOverTime(t *testing.T) {
	s := newAppServer(t)
	s.ok("POST", "/tables", map[string]any{"name": "visits", "columns": []map[string]string{
		{"name": "at", "type": "date"}, {"name": "far", "type": "date"}, {"name": "today", "type": "date"}, {"name": "never", "type": "date"},
		{"name": "written", "type": "text"}, {"name": "city", "type": "text"}, {"name": "spent", "type": "number"}}}, nil)
	for _, row := range []map[string]any{
		{"at": "2026-12-01T01:30:00Z", "far": "2020-03-01", "today": "2026-12-01T12:00:00Z", "written": "01/12/2026", "city": "Porto", "spent": 10}, // November 30th in São Paulo
		{"at": "2026-12-01T12:00:00Z", "far": "2026-07-01", "today": "2026-12-01T13:00:00Z", "written": "2026-12-01", "city": "Lima", "spent": 20},
		{"at": "2026-12-01T18:00:00Z", "far": "2026-08-01", "today": "2026-12-01T14:00:00Z", "written": "2026-12-03", "city": "Porto", "spent": 40},
		{"at": "2026-12-03T18:00:00Z", "far": "2026-08-01", "today": "2026-12-01T15:00:00Z", "city": "Lima", "spent": 5},
		{"city": "Lima", "spent": 1},
	} {
		s.ok("POST", "/tables/visits/rows", row, nil)
	}
	cases := []struct {
		with map[string]any
		want string
	}{
		{map[string]any{"x": "at", "op": "count", "kind": "bar"}, "day: -=1 2026-11-30=1 2026-12-01=2 2026-12-02=0 2026-12-03=1"},
		{map[string]any{"x": "at", "op": "sum", "y": "spent"}, "day: -=1 2026-11-30=10 2026-12-01=60 2026-12-02=0 2026-12-03=5"},
		{map[string]any{"x": "at", "op": "avg", "y": "spent", "kind": "bar"}, "day: -=1 2026-11-30=10 2026-12-01=30 2026-12-02=none 2026-12-03=5"},
		{map[string]any{"x": "at", "op": "avg", "y": "spent", "kind": "line"}, "day: -=1 2026-11-30=10 2026-12-01=30 2026-12-03=5"},
		{map[string]any{"x": "at", "op": "count", "kind": "pie", "series": "city"}, "day: -=1 2026-11-30=1 2026-12-01=2 2026-12-03=1"},
		{map[string]any{"x": "at", "op": "count", "by": "month"}, "month: -=1 2026-11-01=1 2026-12-01=3"},
		{map[string]any{"x": "at", "by": "week"}, "week: -=1 2026-11-30=4"},
		{map[string]any{"x": "at", "by": "year", "y": "spent"}, "year: -=1 2026-01-01=75"},
		{map[string]any{"x": "at", "op": "count", "series": "city"}, "day: - Lima=1 2026-11-30 Porto=1 2026-12-01 Lima=1 2026-12-01 Porto=1 2026-12-02 Lima=0 2026-12-03 Lima=1"},
		{map[string]any{"x": "far", "op": "count"}, "year: -=1 2020-01-01=1 2021-01-01=0 2022-01-01=0 2023-01-01=0 2024-01-01=0 2025-01-01=0 2026-01-01=3"},
		{map[string]any{"x": "far", "op": "count", "where": []any{map[string]any{"column": "far", "op": "gte", "value": "2026-01-01"}}}, "day: 2026-07-01=1"},
		{map[string]any{"x": "today", "op": "count", "kind": "bar"}, "day: -=1 2026-12-01=4"},
		// Dates somebody wrote in a text column, once told they are dates.
		{map[string]any{"x": "written", "op": "count", "by": "day"}, "day: -=2 2026-12-01=2 2026-12-02=0 2026-12-03=1"},
		{map[string]any{"x": "written", "op": "count"}, ": -=2 01/12/2026=1 2026-12-01=1 2026-12-03=1"},
		// No dates to group: each value is a point, as before.
		{map[string]any{"x": "city", "op": "count", "by": "month"}, ": Lima=3 Porto=2"},
		{map[string]any{"x": "city", "by": "month"}, ": Lima=3 Porto=2"},
		{map[string]any{"x": "never", "by": "month"}, ": -=5"},
		{map[string]any{"x": "at", "y": "spent"}, ": -=1 2026-12-01T01:30:00Z=10 2026-12-01T12:00:00Z=20 2026-12-01T18:00:00Z=40 2026-12-03T18:00:00Z=5"},
		{map[string]any{"x": "today", "op": "max", "y": "spent"}, ": -=1 2026-12-01T12:00:00Z=10 2026-12-01T13:00:00Z=20 2026-12-01T14:00:00Z=40 2026-12-01T15:00:00Z=5"},
	}
	var blocks []domain.AppBlock
	for _, c := range cases {
		c.with["table"] = "visits"
		blocks = append(blocks, domain.AppBlock{Type: "chart", W: 12, H: 6, Props: c.with})
	}
	var a domain.App
	s.ok("POST", "/apps", domain.App{Name: "Harbor Coffee", Slug: "harbor", Access: domain.AppPublic, Pages: []domain.AppPage{{Title: "Visits", Blocks: blocks}}}, &a)
	for i, b := range a.Pages[0].Sections[0].Blocks {
		path := "/apps/" + a.ID + "/blocks/" + b.ID + "/data?tz=" + url.QueryEscape("America/Sao_Paulo")
		code, raw := s.do("", "GET", path, nil)
		if code != http.StatusOK {
			t.Errorf("%v: %d %s", cases[i].with, code, raw)
			continue
		}
		want := cases[i].want
		if i == 10 { // the filter leaves July and August
			want = "day: 2026-07-01=1 " + daysOfJuly(2, 31) + " 2026-08-01=2"
		}
		if got := said(t, raw); got != want {
			t.Errorf("%v:\n%s, want\n%s", cases[i].with, got, want)
		}
	}

	// The same instants on another calendar.
	first := a.Pages[0].Sections[0].Blocks[0].ID
	if _, raw := s.do("", "GET", "/apps/"+a.ID+"/blocks/"+first+"/data?tz=UTC", nil); said(t, raw) != "day: -=1 2026-12-01=3 2026-12-02=0 2026-12-03=1" {
		t.Errorf("in UTC: %s", raw)
	}
}

func daysOfJuly(from, to int) string {
	var out []string
	for d := from; d <= to; d++ {
		out = append(out, fmt.Sprintf("2026-07-%02d=0", d))
	}
	return strings.Join(out, " ")
}

// The server takes only the periods there are, in a file too, and gives the
// setting back as it was.
func TestChartPeriodIsChecked(t *testing.T) {
	s := newAppServer(t)
	page := func(by any) domain.App {
		return domain.App{Name: "Harbor Coffee", Slug: "harbor", Pages: []domain.AppPage{{Title: "Visits", Blocks: []domain.AppBlock{
			{Type: "chart", W: 12, H: 6, Props: map[string]any{"table": "orders", "x": "created_at", "op": "count", "by": by}}}}}}
	}
	for _, by := range []any{"hour", "Month", 7, true} {
		if code, raw := s.do(s.member, "POST", "/workspaces/"+s.ws+"/apps", page(by)); code != http.StatusBadRequest || !strings.Contains(raw, "day, week, month, year") {
			t.Errorf("by %v: %d %s", by, code, raw)
		}
	}
	var a domain.App
	s.ok("POST", "/apps", page("month"), &a)
	file := ctlOK(t, "app", "show", "harbor")
	has(t, file, "by: month")
	// Without a choice, as the editor leaves it.
	s.ok("PUT", "/apps/"+a.ID, page(""), &a)
	if code, raw := s.do(s.member, "GET", "/apps/"+a.ID+"/blocks/"+a.Pages[0].Sections[0].Blocks[0].ID+"/data", nil); code != http.StatusOK || !strings.HasPrefix(said(t, raw), ": ") {
		t.Errorf("a line of a single day: %d %s", code, raw)
	}
}
