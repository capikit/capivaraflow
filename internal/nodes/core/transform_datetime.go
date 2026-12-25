package core

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // time zones work on hosts without a zoneinfo database

	"capivaraflow/internal/domain"
	"capivaraflow/internal/nodes"
)

var dateUnits = []nodes.Option{
	{Value: "seconds", Label: "Seconds"}, {Value: "minutes", Label: "Minutes"}, {Value: "hours", Label: "Hours"},
	{Value: "days", Label: "Days"}, {Value: "weeks", Label: "Weeks"}, {Value: "months", Label: "Months"},
	{Value: "years", Label: "Years"},
}

var dateFormats = []nodes.Option{
	{Value: "iso", Label: "ISO 8601 (2026-03-01T14:30:00Z)"},
	{Value: "date", Label: "Date (2026-03-01)"},
	{Value: "datetime", Label: "Date and time (2026-03-01 14:30:00)"},
	{Value: "time", Label: "Time (14:30:00)"},
	{Value: "human", Label: "Readable (Mar 1, 2026 2:30 PM)"},
	{Value: "rfc1123", Label: "Web and e-mail (Sun, 01 Mar 2026 14:30:00 +0000)"},
	{Value: "unix", Label: "Unix seconds"},
	{Value: "unixMs", Label: "Unix milliseconds"},
	{Value: "custom", Label: "Custom pattern"},
}

const dateTokenHelp = "Tokens: YYYY YY MMMM MMM MM M DD D dddd ddd HH hh h mm m ss s SSS A a Z ZZ z; text in [brackets] is kept as is."

func datetimeNode() nodes.Node {
	notNow := []string{"parse", "format", "add", "subtract", "diff", "startOf", "endOf", "convert", "extract"}
	producesDate := []string{"now", "parse", "format", "add", "subtract", "startOf", "endOf", "convert"}
	return define(nodes.Descriptor{
		Type: "core.datetime", DisplayName: "Date and time", Category: "data", Icon: "calendar-clock", Kind: nodes.KindAction,
		Description: "Reads, formats and calculates dates: now, add or subtract time, differences, start or end of a period, time zones and parts like weekday.",
		Params: []nodes.ParamSpec{
			{Name: "operation", Label: "Operation", Type: nodes.TOptions, Default: "format", NoExpr: true, Options: []nodes.Option{
				{Value: "now", Label: "Current date and time"},
				{Value: "parse", Label: "Read a date from text"},
				{Value: "format", Label: "Format a date"},
				{Value: "add", Label: "Add time"},
				{Value: "subtract", Label: "Subtract time"},
				{Value: "diff", Label: "Time between two dates"},
				{Value: "startOf", Label: "Start of a period"},
				{Value: "endOf", Label: "End of a period"},
				{Value: "convert", Label: "Change time zone"},
				{Value: "extract", Label: "Get a part (year, weekday…)"}}},
			{Name: "value", Label: "Date", Type: nodes.TString, Placeholder: "{{ $json.createdAt }}", ShowIf: map[string][]string{"operation": notNow},
				Description: "Text, Unix seconds or milliseconds."},
			{Name: "inputFormat", Advanced: true, Label: "Date is written as", Type: nodes.TOptions, Default: "auto", NoExpr: true, ShowIf: map[string][]string{"operation": notNow},
				Options: []nodes.Option{
					{Value: "auto", Label: "Detect automatically"}, {Value: "unix", Label: "Unix seconds"},
					{Value: "unixMs", Label: "Unix milliseconds"}, {Value: "custom", Label: "Custom pattern"}}},
			{Name: "inputPattern", Advanced: true, Label: "Input pattern", Type: nodes.TString, NoExpr: true, Placeholder: "DD/MM/YYYY HH:mm",
				ShowIf: map[string][]string{"inputFormat": {"custom"}}, Description: dateTokenHelp},
			{Name: "amount", Label: "Amount", Type: nodes.TNumber, Default: 1, ShowIf: map[string][]string{"operation": {"add", "subtract"}}},
			{Name: "unit", Label: "Unit", Type: nodes.TOptions, Default: "days", NoExpr: true, Options: append([]nodes.Option{{Value: "milliseconds", Label: "Milliseconds"}}, dateUnits...),
				ShowIf: map[string][]string{"operation": {"add", "subtract", "diff"}}},
			{Name: "value2", Label: "Second date", Type: nodes.TString, Placeholder: "{{ $json.closedAt }}", ShowIf: map[string][]string{"operation": {"diff"}},
				Description: "The result is second date minus first date. Empty: now."},
			{Name: "wholeUnits", Advanced: true, Label: "Whole units only", Type: nodes.TBoolean, Default: true, NoExpr: true, ShowIf: map[string][]string{"operation": {"diff"}}},
			{Name: "period", Label: "Period", Type: nodes.TOptions, Default: "day", NoExpr: true, ShowIf: map[string][]string{"operation": {"startOf", "endOf"}},
				Options: []nodes.Option{
					{Value: "minute", Label: "Minute"}, {Value: "hour", Label: "Hour"}, {Value: "day", Label: "Day"},
					{Value: "week", Label: "Week"}, {Value: "month", Label: "Month"}, {Value: "quarter", Label: "Quarter"},
					{Value: "year", Label: "Year"}}},
			{Name: "weekStart", Advanced: true, Label: "Weeks start on", Type: nodes.TOptions, Default: "monday", NoExpr: true, ShowIf: map[string][]string{"period": {"week"}},
				Options: []nodes.Option{{Value: "monday", Label: "Monday"}, {Value: "sunday", Label: "Sunday"}}},
			{Name: "part", Label: "Part", Type: nodes.TOptions, Default: "weekday", NoExpr: true, ShowIf: map[string][]string{"operation": {"extract"}},
				Options: []nodes.Option{
					{Value: "year", Label: "Year"}, {Value: "quarter", Label: "Quarter"}, {Value: "month", Label: "Month (1-12)"},
					{Value: "monthName", Label: "Month name"}, {Value: "day", Label: "Day of month"},
					{Value: "weekday", Label: "Weekday (1 Monday - 7 Sunday)"}, {Value: "weekdayName", Label: "Weekday name"},
					{Value: "week", Label: "Week of year (ISO)"}, {Value: "dayOfYear", Label: "Day of year"},
					{Value: "hour", Label: "Hour"}, {Value: "minute", Label: "Minute"}, {Value: "second", Label: "Second"},
					{Value: "unix", Label: "Unix seconds"}}},
			{Name: "toTimezone", Label: "New time zone", Type: nodes.TString, Placeholder: "Europe/Lisbon", ShowIf: map[string][]string{"operation": {"convert"}}},
			{Name: "format", Label: "Output format", Type: nodes.TOptions, Default: "iso", NoExpr: true, Options: dateFormats,
				ShowIf: map[string][]string{"operation": producesDate}},
			{Name: "pattern", Label: "Output pattern", Type: nodes.TString, NoExpr: true, Placeholder: "DD/MM/YYYY HH:mm",
				ShowIf: map[string][]string{"format": {"custom"}}, Description: dateTokenHelp},
			{Name: "timezone", Advanced: true, Label: "Time zone", Type: nodes.TString, Placeholder: "UTC or America/Sao_Paulo",
				Description: "Used for dates written without an offset, for periods (where a day starts) and for the output. Empty: UTC."},
			{Name: "output", Advanced: true, Label: "Result field", Type: nodes.TString, Placeholder: "automatic",
				Description: "Empty: date (or now, difference, or the part's name)."},
		},
		AgentHints: `Runs per item and adds the result to the item. Examples: ` +
			`{"operation":"now","format":"date","timezone":"America/Sao_Paulo","output":"today"}; ` +
			`{"operation":"add","value":"{{ $json.dueDate }}","amount":30,"unit":"days","format":"date"}; ` +
			`{"operation":"diff","value":"{{ $json.createdAt }}","value2":"","unit":"days","output":"ageDays"} (second date empty = now); ` +
			`{"operation":"parse","value":"{{ $json.data }}","inputFormat":"custom","inputPattern":"DD/MM/YYYY","format":"iso"}; ` +
			`{"operation":"startOf","period":"month"}; {"operation":"extract","part":"weekdayName"}. ` +
			`Patterns use tokens YYYY MM DD HH mm ss (also MMM, dddd, A, Z). Auto detection reads ISO 8601, "2026-03-01 14:30", RFC 1123 and Unix numbers. Formats unix/unixMs output numbers.`,
	}, func(c nodes.Context) (nodes.Result, error) {
		op := rawString(c, "operation")
		in := itemsOrEmpty(c)
		out := make([]domain.Item, 0, len(in))
		for i, it := range in {
			v, field, err := dateOp(c, op, i)
			if err != nil {
				return nil, fmt.Errorf("item %d: %w", i, err)
			}
			name, err := outputName(c, i, field)
			if err != nil {
				return nil, err
			}
			m := copyItem(it)
			SetPath(m, name, v)
			out = append(out, m)
		}
		return nodes.Main(out), nil
	})
}

func dateOp(c nodes.Context, op string, i int) (any, string, error) {
	tzName, err := c.String("timezone", i)
	if err != nil {
		return nil, "", err
	}
	loc, err := loadZone(tzName)
	if err != nil {
		return nil, "", err
	}
	readDate := func(param string, emptyIsNow bool) (time.Time, error) {
		raw, err := c.Param(param, i)
		if err != nil {
			return time.Time{}, err
		}
		if emptyIsNow && isEmptyValue(raw) {
			return time.Now().In(loc), nil
		}
		t, err := parseDate(raw, rawString(c, "inputFormat"), rawString(c, "inputPattern"), loc)
		if err == nil && readsAsDay(op, rawString(c, "part"), rawString(c, "format"), rawString(c, "pattern")) && isDay(raw, t) {
			t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
		}
		return t, err
	}
	output := func(t time.Time) (any, error) {
		return formatDate(t.In(loc), rawString(c, "format"), rawString(c, "pattern"))
	}
	if op == "now" {
		v, err := output(time.Now())
		return v, "now", err
	}
	t, err := readDate("value", false)
	if err != nil {
		return nil, "", err
	}
	switch op {
	case "parse", "format":
		v, err := output(t)
		return v, "date", err
	case "add", "subtract":
		n, err := c.Number("amount", i)
		if err != nil {
			return nil, "", err
		}
		if op == "subtract" {
			n = -n
		}
		t, err = addDuration(t.In(loc), n, rawString(c, "unit"))
		if err != nil {
			return nil, "", err
		}
		v, err := output(t)
		return v, "date", err
	case "diff":
		t2, err := readDate("value2", true)
		if err != nil {
			return nil, "", fmt.Errorf("second date: %w", err)
		}
		whole := true
		if b, ok := c.Raw("wholeUnits").(bool); ok {
			whole = b
		}
		return dateDiff(t.In(loc), t2.In(loc), rawString(c, "unit"), whole), "difference", nil
	case "startOf", "endOf":
		week := time.Monday
		if rawString(c, "weekStart") == "sunday" {
			week = time.Sunday
		}
		s, next := periodBounds(t.In(loc), rawString(c, "period"), week)
		if op == "endOf" {
			s = next.Add(-time.Millisecond)
		}
		v, err := output(s)
		return v, "date", err
	case "convert":
		zone, err := c.String("toTimezone", i)
		if err != nil {
			return nil, "", err
		}
		if strings.TrimSpace(zone) == "" {
			return nil, "", fmt.Errorf("new time zone is empty")
		}
		to, err := loadZone(zone)
		if err != nil {
			return nil, "", err
		}
		v, err := formatDate(t.In(to), rawString(c, "format"), rawString(c, "pattern"))
		return v, "date", err
	case "extract":
		part := rawString(c, "part")
		v, err := datePart(t.In(loc), part)
		return v, part, err
	}
	return nil, "", fmt.Errorf("unknown operation %q", op)
}

// isDay tells a day with no time of its own from a moment: tables, and most
// services, hand "2026-12-01" over as its midnight in UTC, which on the clock
// of America/Sao_Paulo would be the evening of November 30.
func isDay(raw any, t time.Time) bool {
	if _, text := raw.(string); !text {
		return false
	}
	_, off := t.Zone()
	h, m, s := t.Clock()
	return off == 0 && h == 0 && m == 0 && s == 0 && t.Nanosecond() == 0
}

// readsAsDay reports whether what is asked of a date is about its day. When
// it is about the hour, midnight in UTC is a moment like any other.
func readsAsDay(op, part, format, pattern string) bool {
	switch op {
	case "startOf", "endOf", "diff":
		return true
	case "extract":
		return !slices.Contains([]string{"hour", "minute", "second", "unix"}, part)
	case "parse", "format", "add", "subtract":
		if format != "custom" {
			return format == "date"
		}
		hour := false
		eachToken(pattern, func(layout string) string {
			hour = hour || slices.Contains([]string{"15", "03", "3", "04", "4", "05", "5", "000", "PM", "pm"}, layout)
			return ""
		})
		return !hour
	}
	return false // now, convert
}

func loadZone(name string) (*time.Location, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.EqualFold(name, "utc") {
		return time.UTC, nil
	}
	if strings.EqualFold(name, "local") {
		return time.Local, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("unknown time zone %q (use names like UTC, America/Sao_Paulo, Europe/Berlin)", name)
	}
	return loc, nil
}

var autoLayouts = []string{
	time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04", "2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05Z07:00", "2006-01-02 15:04:05 -0700", "2006-01-02 15:04:05.999999999", "2006-01-02 15:04", "2006-01-02",
	time.RFC1123Z, time.RFC1123, time.RFC850, time.RFC822Z, time.RFC822, time.ANSIC, time.UnixDate,
	"Mon, 2 Jan 2006 15:04:05 -0700", "2 Jan 2006 15:04:05", "2 Jan 2006", "Jan 2, 2006 3:04 PM", "Jan 2, 2006",
	"January 2, 2006", "2006/01/02 15:04:05", "2006/01/02", "20060102T150405Z0700", "20060102",
}

// parseDate reads a date from text or a Unix number.
func parseDate(v any, format, pattern string, loc *time.Location) (time.Time, error) {
	if t, ok := v.(time.Time); ok {
		return t, nil
	}
	if f, isNum := toNumber(v); isNum {
		switch format {
		case "unixMs":
			return time.UnixMilli(int64(f)).In(loc), nil
		case "unix":
			return unixFloat(f).In(loc), nil
		case "custom":
		default:
			if math.Abs(f) >= 1e11 { // milliseconds: seconds this big are after year 5000
				return time.UnixMilli(int64(f)).In(loc), nil
			}
			return unixFloat(f).In(loc), nil
		}
	}
	s := strings.TrimSpace(stringValue(v))
	if s == "" {
		return time.Time{}, fmt.Errorf("the date is empty")
	}
	switch format {
	case "unix", "unixMs":
		return time.Time{}, fmt.Errorf("%q is not a Unix number", s)
	case "custom":
		if pattern == "" {
			return time.Time{}, fmt.Errorf("input pattern is empty")
		}
		t, err := time.ParseInLocation(goLayout(pattern), s, loc)
		if err != nil {
			return time.Time{}, fmt.Errorf("%q does not match the pattern %q", s, pattern)
		}
		return t, nil
	}
	for _, l := range autoLayouts {
		if t, err := time.ParseInLocation(l, s, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot read %q as a date; set \"Date is written as\" to a custom pattern", s)
}

// toNumber accepts numbers and numeric text (Unix times arrive as either).
func toNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if s == "" || strings.ContainsAny(s, "-:/ T") && !strings.HasPrefix(s, "-") {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	case bool, nil:
		return 0, false
	}
	return toFloat(v)
}

func unixFloat(f float64) time.Time {
	sec, frac := math.Modf(f)
	return time.Unix(int64(sec), int64(frac*1e9))
}

func formatDate(t time.Time, format, pattern string) (any, error) {
	switch format {
	case "date":
		return t.Format("2006-01-02"), nil
	case "datetime":
		return t.Format("2006-01-02 15:04:05"), nil
	case "time":
		return t.Format("15:04:05"), nil
	case "human":
		return t.Format("Jan 2, 2006 3:04 PM"), nil
	case "rfc1123":
		return t.Format(time.RFC1123Z), nil
	case "unix":
		return t.Unix(), nil
	case "unixMs":
		return t.UnixMilli(), nil
	case "custom":
		if pattern == "" {
			return nil, fmt.Errorf("output pattern is empty")
		}
		return formatPattern(t, pattern), nil
	}
	if t.Nanosecond() != 0 {
		return t.Format("2006-01-02T15:04:05.000Z07:00"), nil
	}
	return t.Format(time.RFC3339), nil
}

// dateTokens maps pattern tokens to Go layout elements, longest first.
var dateTokens = []struct{ tok, layout string }{
	{"YYYY", "2006"}, {"YY", "06"}, {"MMMM", "January"}, {"MMM", "Jan"}, {"MM", "01"}, {"M", "1"},
	{"DDDD", "002"}, {"DD", "02"}, {"D", "2"}, {"dddd", "Monday"}, {"ddd", "Mon"},
	{"HH", "15"}, {"H", "15"}, {"hh", "03"}, {"h", "3"}, {"mm", "04"}, {"m", "4"}, {"ss", "05"}, {"s", "5"},
	{"SSS", "000"}, {"A", "PM"}, {"a", "pm"}, {"ZZ", "-0700"}, {"Z", "-07:00"}, {"z", "MST"},
}

// goLayout translates a pattern like "DD/MM/YYYY HH:mm" into Go's layout, to
// read a date with it.
func goLayout(p string) string { return eachToken(p, func(layout string) string { return layout }) }

// formatPattern writes a date with a pattern. What is not a token stays as
// written, digits too: "YYYY-MM-01" is the first day of the month.
func formatPattern(t time.Time, p string) string {
	return eachToken(p, func(layout string) string {
		if layout == "000" { // Go knows it only after a dot
			return fmt.Sprintf("%03d", t.Nanosecond()/int(time.Millisecond))
		}
		return t.Format(layout)
	})
}

// eachToken puts something in the place of each token of a pattern and keeps
// the rest, and what is in [brackets], as it is.
func eachToken(p string, put func(layout string) string) string {
	var b strings.Builder
	for i := 0; i < len(p); {
		if p[i] == '[' {
			if end := strings.IndexByte(p[i:], ']'); end > 0 {
				b.WriteString(p[i+1 : i+end])
				i += end + 1
				continue
			}
		}
		matched := false
		for _, t := range dateTokens {
			if strings.HasPrefix(p[i:], t.tok) {
				b.WriteString(put(t.layout))
				i += len(t.tok)
				matched = true
				break
			}
		}
		if !matched {
			b.WriteByte(p[i])
			i++
		}
	}
	return b.String()
}

func addDuration(t time.Time, n float64, unit string) (time.Time, error) {
	switch unit {
	case "milliseconds":
		return t.Add(time.Duration(n * float64(time.Millisecond))), nil
	case "seconds":
		return t.Add(time.Duration(n * float64(time.Second))), nil
	case "minutes":
		return t.Add(time.Duration(n * float64(time.Minute))), nil
	case "hours":
		return t.Add(time.Duration(n * float64(time.Hour))), nil
	case "days", "weeks", "months", "years":
		whole, frac := math.Modf(n)
		if frac != 0 && (unit == "months" || unit == "years") {
			return t, fmt.Errorf("%s must be a whole number", unit)
		}
		days := 1
		if unit == "weeks" {
			days = 7
		}
		switch unit {
		case "months":
			return t.AddDate(0, int(whole), 0), nil
		case "years":
			return t.AddDate(int(whole), 0, 0), nil
		}
		// Calendar days keep the wall clock across daylight-saving changes.
		t = t.AddDate(0, 0, int(whole)*days)
		return t.Add(time.Duration(frac * float64(days) * 24 * float64(time.Hour))), nil
	}
	return t, fmt.Errorf("unknown unit %q", unit)
}

func dateDiff(a, b time.Time, unit string, whole bool) float64 {
	var v float64
	d := b.Sub(a)
	switch unit {
	case "milliseconds":
		v = float64(d.Milliseconds())
	case "seconds":
		v = d.Seconds()
	case "minutes":
		v = d.Minutes()
	case "hours":
		v = d.Hours()
	case "weeks":
		v = d.Hours() / 24 / 7
	case "months", "years":
		months := (b.Year()-a.Year())*12 + int(b.Month()-a.Month())
		// Count a month only when the day and time have been reached.
		anchor := a.AddDate(0, months, 0)
		if months > 0 && anchor.After(b) {
			months--
		} else if months < 0 && anchor.Before(b) {
			months++
		}
		rest := b.Sub(a.AddDate(0, months, 0)).Hours() / 24 / 30.436875
		v = float64(months) + rest
		if unit == "years" {
			v /= 12
		}
	default: // days
		v = d.Hours() / 24
	}
	if whole {
		return math.Trunc(v)
	}
	return round(v, 6)
}

// periodBounds is the start of t's period and the start of the next one.
func periodBounds(t time.Time, period string, weekStart time.Weekday) (time.Time, time.Time) {
	y, m, d := t.Date()
	loc := t.Location()
	switch period {
	case "minute":
		s := t.Truncate(time.Minute)
		return s, s.Add(time.Minute)
	case "hour":
		s := time.Date(y, m, d, t.Hour(), 0, 0, 0, loc)
		return s, s.Add(time.Hour)
	case "week":
		back := (int(t.Weekday()) - int(weekStart) + 7) % 7
		s := time.Date(y, m, d-back, 0, 0, 0, 0, loc)
		return s, s.AddDate(0, 0, 7)
	case "month":
		s := time.Date(y, m, 1, 0, 0, 0, 0, loc)
		return s, s.AddDate(0, 1, 0)
	case "quarter":
		s := time.Date(y, ((m-1)/3)*3+1, 1, 0, 0, 0, 0, loc)
		return s, s.AddDate(0, 3, 0)
	case "year":
		s := time.Date(y, 1, 1, 0, 0, 0, 0, loc)
		return s, s.AddDate(1, 0, 0)
	}
	s := time.Date(y, m, d, 0, 0, 0, 0, loc)
	return s, s.AddDate(0, 0, 1)
}

func datePart(t time.Time, part string) (any, error) {
	switch part {
	case "year":
		return t.Year(), nil
	case "quarter":
		return (int(t.Month())-1)/3 + 1, nil
	case "month":
		return int(t.Month()), nil
	case "monthName":
		return t.Month().String(), nil
	case "day":
		return t.Day(), nil
	case "weekday":
		wd := int(t.Weekday())
		if wd == 0 {
			wd = 7
		}
		return wd, nil
	case "weekdayName":
		return t.Weekday().String(), nil
	case "week":
		_, w := t.ISOWeek()
		return w, nil
	case "dayOfYear":
		return t.YearDay(), nil
	case "hour":
		return t.Hour(), nil
	case "minute":
		return t.Minute(), nil
	case "second":
		return t.Second(), nil
	case "unix":
		return t.Unix(), nil
	}
	return nil, fmt.Errorf("unknown part %q", part)
}
