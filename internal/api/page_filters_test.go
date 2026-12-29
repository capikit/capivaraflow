package api

import (
	"context"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"capivaraflow/internal/domain"
	"capivaraflow/internal/userdata"
)

// "Today" on a page is the visitor's day: the server may be hours ahead or
// behind. The two clocks here are 26 hours apart, so they never show the same
// day.
func TestPeriodsFollowTheVisitorsClock(t *testing.T) {
	ctx := context.Background()
	st := userdata.New(t.TempDir())
	defer st.Close()
	day := func(zone string) string {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		return time.Now().In(loc).Format("2006-01-02")
	}
	const ahead, behind = "Pacific/Kiritimati", "Etc/GMT+12"
	if _, err := st.CreateTable(ctx, "ws", "sales", []userdata.Column{{Name: "day", Type: userdata.Date}, {Name: "kind", Type: userdata.Text}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Insert(ctx, "ws", "sales", []map[string]any{{"day": day(ahead), "kind": "new"}, {"day": day(behind), "kind": "50% off"}}); err != nil {
		t.Fatal(err)
	}
	page := domain.AppPage{Filters: []domain.AppFilter{
		{ID: "p", Kind: "period", Column: "day", Default: "today"},
		{ID: "k", Kind: "select", Column: "kind", Options: []string{"new", "50% off"}},
		{ID: "s", Kind: "search", Column: "kind"},
		{ID: "x", Kind: "search", Column: "not_here"},
	}}
	count := func(query url.Values) int {
		t.Helper()
		r := httptest.NewRequest("GET", "/?"+query.Encode(), nil)
		_, n, err := st.Select(ctx, "ws", "sales", userdata.Query{Where: pageFilters(r, st, "ws", page, "sales")})
		if err != nil {
			t.Fatal(err)
		}
		return int(n)
	}
	for _, c := range []struct {
		say   string
		query url.Values
		want  int
	}{
		{"today, a day ahead", url.Values{"tz": {ahead}}, 1},
		{"today, a day behind", url.Values{"tz": {behind}}, 2},
		{"a week, a day ahead", url.Values{"tz": {ahead}, "f.p": {"7d"}}, 2},
		{"all", url.Values{"f.p": {"all"}}, 2},
		{"a time zone nobody knows", url.Values{"tz": {"../etc/passwd"}, "f.p": {"30d"}}, 2},
		{"a choice", url.Values{"f.p": {"all"}, "f.k": {"new"}}, 1},
		{"a choice that is not offered", url.Values{"f.p": {"all"}, "f.k": {"secret"}}, 2},
		{"a search", url.Values{"f.p": {"all"}, "f.s": {"50%"}}, 1},
		{"a search of what is not there", url.Values{"f.p": {"all"}, "f.s": {"%"}, "f.x": {"a"}}, 1},
	} {
		if got := count(c.query); got != c.want {
			t.Errorf("%s: %d rows, want %d", c.say, got, c.want)
		}
	}
	if f := pageFilters(httptest.NewRequest("GET", "/", nil), st, "ws", page, "no_table"); f != nil {
		t.Errorf("a table that is not there: %v", f)
	}
	// A choice that starts somewhere: "All" takes it away.
	page = domain.AppPage{Filters: []domain.AppFilter{{ID: "k", Kind: "select", Column: "kind", Default: "new"}, {ID: "p", Kind: "period", Column: "day", Default: "all"}}}
	for query, want := range map[string]int{"": 1, "f.k=": 2, "f.k=&f.p=": 2, "f.k=new": 1} {
		v, _ := url.ParseQuery(query)
		if got := count(v); got != want {
			t.Errorf("%q: %d rows, want %d", query, got, want)
		}
	}
	now := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	for v, want := range map[string]string{"today": "2026-03-02", "7d": "2026-02-24", "30d": "2026-02-01", "90d": "2025-12-03", "year": "2026-01-01", "week": "2026-03-02", "month": "2026-03-01"} {
		if from, ok := domain.PeriodStart(v, now); !ok || from.Format("2006-01-02") != want {
			t.Errorf("%s begins %v, want %s", v, from, want)
		}
	}
	// A week begins on Monday, also when that was last month.
	sunday := time.Date(2026, 3, 1, 23, 0, 0, 0, time.UTC)
	for v, want := range map[string]string{"week": "2026-02-23", "month": "2026-03-01"} {
		if from, _ := domain.PeriodStart(v, sunday); from.Format("2006-01-02") != want {
			t.Errorf("on a Sunday %s begins %v, want %s", v, from, want)
		}
	}
	for _, v := range domain.AppPeriods {
		if _, ok := domain.PeriodStart(v, now); ok == (v == "all") {
			t.Errorf("the period %q has no start of its own", v)
		}
	}
}
