package userdata

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
)

// Grouping rows by the day, the week, the month or the year of a date, on the
// calendar of a time zone.

// CalendarUnits are the stretches of time rows can be grouped by, those a
// chart takes (domain.AppUnits).
var CalendarUnits = []string{"day", "week", "month", "year"}

// MaxPeriods bounds the days, weeks, months or years one question answers:
// the latest ones.
const MaxPeriods = 400

func init() {
	// period_start(value, unit, zone): the first day of the period a date is
	// in, as text; NULL without a date.
	sqlite.MustRegisterDeterministicScalarFunction("period_start", 3, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		value, _ := args[0].(string)
		unit, _ := args[1].(string)
		zone, _ := args[2].(string)
		loc, err := zoneNamed(zone)
		if err != nil {
			return nil, err
		}
		if day, ok := dayIn(value, loc); ok {
			return periodStart(day, unit).Format(time.DateOnly), nil
		}
		return nil, nil
	})
}

var zones sync.Map // name → *time.Location: reading one takes a while, and there is one question per row

func zoneNamed(name string) (*time.Location, error) {
	if loc, ok := zones.Load(name); ok {
		return loc.(*time.Location), nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, err
	}
	zones.Store(name, loc)
	return loc, nil
}

// dayIn is the day of a stored date on the calendar of a zone. A date with no
// time is that day in every zone, as in the conditions (dateBound).
func dayIn(value string, loc *time.Location) (time.Time, bool) {
	value = strings.TrimSpace(value)
	t, err := time.Parse(time.RFC3339Nano, value)
	switch {
	case err != nil: // a text column: the day somebody wrote
		var ok bool
		if t, ok = readDate(value); !ok {
			return time.Time{}, false
		}
	case !strings.HasSuffix(value, "T00:00:00Z"):
		t = t.In(loc)
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
}

// periodStart is the first day of the period a day is in. A week begins on
// Monday, as in the steps, the formulas and the filters of a page.
func periodStart(day time.Time, unit string) time.Time {
	switch unit {
	case "week":
		return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	case "month":
		return day.AddDate(0, 0, 1-day.Day())
	case "year":
		return day.AddDate(0, 0, 1-day.YearDay())
	}
	return day
}

func nextPeriod(start time.Time, unit string) time.Time {
	switch unit {
	case "week":
		return start.AddDate(0, 0, 7)
	case "month":
		return start.AddDate(0, 1, 0)
	case "year":
		return start.AddDate(1, 0, 0)
	}
	return start.AddDate(0, 0, 1)
}

// UnitThatReads is the unit that suits rows between two days: at most about
// sixty points. Days up to two months, months up to five years, then years.
func UnitThatReads(first, last time.Time) string {
	switch {
	case !last.After(first.AddDate(0, 2, 0)):
		return "day"
	case !last.After(first.AddDate(5, 0, 0)):
		return "month"
	}
	return "year"
}

// Days are the first and the last day a date column has in the rows matching
// where, on the calendar of loc. ok is false when it has none, or holds
// something else. With texts, a text column in which people wrote dates counts.
func (s *Store) Days(ctx context.Context, ws, name, column string, texts bool, where []Filter, loc *time.Location) (first, last time.Time, ok bool, err error) {
	db, _, err := s.open(ws)
	if err != nil {
		return first, last, false, err
	}
	t, err := getTable(ctx, db, name, false)
	if err != nil {
		return first, last, false, err
	}
	cond, args, err := t.where(where)
	if err != nil {
		return first, last, false, err
	}
	value := quote(column) // kept in UTC, the dates of a date column sort as text
	switch c, _ := t.column(column); {
	case c.Type == Text && texts:
		value, args = "period_start("+value+", 'day', ?)", append([]any{loc.String(), loc.String()}, args...)
	case c.Type != Date:
		return first, last, false, nil
	}
	var from, to sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT MIN(`+value+`), MAX(`+value+`) FROM `+physical(name)+cond, args...).Scan(&from, &to); err != nil {
		return first, last, false, err
	}
	first, ok = dayIn(from.String, loc)
	last, _ = dayIn(to.String, loc)
	return first, last, ok, nil
}

// Over is how AggregateOver groups the dates of a column: by day, week, month
// or year (Unit), as the calendar of Zone has them.
type Over struct {
	Column string
	Unit   string
	Zone   *time.Location
}

// AggregateOver is Aggregate over time: it answers rows of {group, value}
// and, with seriesBy, a series too, where a group is the first day of its
// period. The rows without a date are in a group of their own (nil), before
// the others. Periods without a row are not in the answer: see FillPeriods.
func (s *Store) AggregateOver(ctx context.Context, ws, name, fn, column string, over Over, seriesBy string, where []Filter) ([]map[string]any, error) {
	if !slices.Contains(CalendarUnits, over.Unit) {
		return nil, fmt.Errorf("rows are grouped by %s, not by %q", strings.Join(CalendarUnits, ", "), over.Unit)
	}
	db, _, err := s.open(ws)
	if err != nil {
		return nil, err
	}
	t, err := getTable(ctx, db, name, false)
	if err != nil {
		return nil, err
	}
	expr, err := t.aggregate(fn, column)
	if err != nil {
		return nil, err
	}
	date, ok := t.column(over.Column)
	if !ok {
		return nil, fmt.Errorf("table %s has no column %q", name, over.Column)
	}
	if date.Type != Date && date.Type != Text {
		return nil, fmt.Errorf("the column %s of the table %s holds no dates, so its rows have no %s", over.Column, name, over.Unit)
	}
	var series Column
	limit, sr := MaxPeriods, "NULL"
	if seriesBy != "" {
		if series, ok = t.column(seriesBy); !ok {
			return nil, fmt.Errorf("table %s has no column %q", name, seriesBy)
		}
		limit, sr = 10*MaxPeriods, grouping(series)
	}
	cond, args, err := t.where(where)
	if err != nil {
		return nil, err
	}
	// The latest are the ones kept when there are more than fit.
	q := `SELECT period_start(` + quote(over.Column) + `, ?, ?), ` + sr + `, ` + expr + ` FROM ` + physical(name) + cond +
		` GROUP BY 1, 2 ORDER BY 1 DESC, 2 DESC LIMIT ` + fmt.Sprint(limit)
	rows, err := db.QueryContext(ctx, q, append([]any{over.Unit, over.Zone.String()}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for periods := 0; rows.Next(); {
		var g, sv, v any
		if err := rows.Scan(&g, &sv, &v); err != nil {
			return nil, err
		}
		m := map[string]any{"group": nil, "value": decode(Number, v)}
		if day, is := decode(Text, g).(string); is {
			m["group"] = day + "T00:00:00Z" // a day, as every date column keeps it
		}
		if seriesBy != "" {
			m["series"] = decode(series.Type, sv)
		}
		if len(out) == 0 || out[len(out)-1]["group"] != m["group"] {
			if periods++; periods > MaxPeriods {
				break
			}
		}
		out = append(out, m)
	}
	slices.Reverse(out)
	return out, rows.Err()
}

// FillPeriods are the periods from the first group of AggregateOver to its
// last that have no row: what a chart over time shows as empty. There are none
// when the whole stretch has more than MaxPeriods of them.
func FillPeriods(groups []map[string]any, unit string) []string {
	have := map[string]bool{}
	var first, last time.Time
	for _, g := range groups {
		text, _ := g["group"].(string)
		day, err := time.Parse(time.RFC3339, text)
		if err != nil {
			continue
		}
		if len(have) == 0 {
			first = day
		}
		have[text], last = true, day
	}
	var out []string
	for day, n := first, 1; len(have) > 0 && !day.After(last); day, n = nextPeriod(day, unit), n+1 {
		if n > MaxPeriods {
			return nil
		}
		if text := day.Format(time.RFC3339); !have[text] {
			out = append(out, text)
		}
	}
	return out
}
