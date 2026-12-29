package api

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"capivaraflow/internal/userdata"
)

// Charts over time: the rows of a day, a week, a month or a year are one point.

// chartUnit is what the rows of a chart are grouped by when its horizontal
// axis is a date: what its author chose or, for a chart that combines rows and
// does not say, what suits the days they are from. It is "" when each value of
// the axis is a point of its own: the axis is no date, nothing is combined, or
// a line has the moments of one day only (one point would be no line).
func chartUnit(ctx context.Context, st *userdata.Store, ws, table string, p map[string]any, where []userdata.Filter, zone *time.Location) (string, error) {
	chosen := chartBy(p)
	if chosen == "" && propStr(p, "op") == "" {
		return "", nil
	}
	first, last, ok, err := st.Days(ctx, ws, table, propStr(p, "x"), chosen != "", where, zone)
	kind := propStr(p, "kind")
	switch {
	case err != nil || !ok:
		return "", err
	case chosen != "":
		return chosen, nil
	case first.Equal(last) && kind != "bar" && kind != "pie":
		return "", nil
	}
	return userdata.UnitThatReads(first, last), nil
}

// chartBy is the period a chart was told to group its dates by; "" without one.
func chartBy(p map[string]any) string {
	if by := propStr(p, "by"); slices.Contains(userdata.CalendarUnits, by) {
		return by
	}
	return ""
}

// chartOp is how a chart that groups its rows combines them: one that does
// not say sums its value column, or counts the rows when it has none.
func chartOp(p map[string]any) string {
	op := propStr(p, "op")
	if op == "" && propStr(p, "y") == "" {
		return "count"
	}
	return cmp.Or(op, "sum")
}

// chartOverTime has a point for each day, week, month or year, named by its
// first day. One in the middle without a row is there too: it counts and sums
// 0. It has no average, no smallest and no largest, so a line goes past it and
// bars leave its place empty.
func chartOverTime(ctx context.Context, st *userdata.Store, ws, table, unit string, p map[string]any, where []userdata.Filter, zone *time.Location) (map[string]any, error) {
	op, kind, series := chartOp(p), propStr(p, "kind"), propStr(p, "series")
	if kind == "pie" {
		series = ""
	}
	groups, err := st.AggregateOver(ctx, ws, table, op, propStr(p, "y"), userdata.Over{Column: propStr(p, "x"), Unit: unit, Zone: zone}, series, where)
	if err != nil {
		return nil, err
	}
	var none any
	if op == "count" || op == "sum" {
		none = 0
	}
	if kind == "bar" || kind != "pie" && none != nil {
		for _, day := range userdata.FillPeriods(groups, unit) {
			groups = append(groups, map[string]any{"group": day, "value": none, "series": groups[0]["series"]})
		}
		slices.SortStableFunc(groups, func(a, b map[string]any) int {
			x, _ := a["group"].(string)
			y, _ := b["group"].(string)
			return cmp.Compare(x, y)
		})
	}
	out := chartPoints(groups, series != "")
	out["by"], out["none"] = unit, none
	return out, nil
}

// chartPoints are the points of a chart: {x, y} and, with a series column, s,
// the line or the colour each belongs to.
func chartPoints(groups []map[string]any, series bool) map[string]any {
	names := []string{}
	pts := make([]map[string]any, 0, len(groups))
	for _, g := range groups {
		pt := map[string]any{"x": g["group"], "y": g["value"]}
		if series {
			name := fmt.Sprint(g["series"])
			if g["series"] == nil || name == "" {
				name = "—"
			}
			if !slices.Contains(names, name) {
				if len(names) == 8 { // more would not be readable
					continue
				}
				names = append(names, name)
			}
			pt["s"] = name
		}
		pts = append(pts, pt)
	}
	if !series {
		return map[string]any{"points": pts}
	}
	return map[string]any{"points": pts, "series": names}
}
