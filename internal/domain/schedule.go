package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// ParseSchedule reads when something runs, as people write it: a cron line
// (minute hour day month weekday), a time zone before it (CRON_TZ=Area/City)
// or a word (@daily, @every 1h). L as the day is the last one of the month,
// whichever that is, and LW the last from Monday to Friday, alone or with
// others (15,L). Whatever is typed gives a schedule or an error: every schedule
// of the server is read here.
func ParseSchedule(line string) (cron.Schedule, error) {
	line = strings.TrimSpace(line)
	day := 2 // which part of the line says the days
	if strings.HasPrefix(line, "TZ=") || strings.HasPrefix(line, "CRON_TZ=") {
		// The parser ends the time zone at the first space, and takes for
		// granted that there is one.
		if !strings.Contains(line, " ") {
			return nil, fmt.Errorf("%q says only the time zone: write the times after it, like CRON_TZ=UTC 0 3 * * *", line)
		}
		day++
	}
	if parts := strings.Fields(line); len(parts) == day+3 {
		if others, ends := cutMonthEnds(parts[day]); len(ends) > 0 {
			return parseMonthEnds(parts, day, others, ends)
		}
	}
	return cron.ParseStandard(line)
}

// monthEnds are the days that no number says, as each month has another, and
// the numbers each may have. Nobody tells the server the holidays: LW may be one.
var monthEnds = map[string]struct {
	what, among string
	is          func(time.Time) bool
}{
	"L":  {"the last day of the month, on any day of the week", "28-31", endsMonth},
	"LW": {"the last day of the month from Monday to Friday", "26-31", endsWeekdays},
}

// cutMonthEnds takes L and LW out of a list of days.
func cutMonthEnds(days string) (others, ends []string) {
	for d := range strings.SplitSeq(days, ",") {
		if name := strings.ToUpper(d); monthEnds[name].is != nil {
			ends = append(ends, name)
		} else {
			others = append(others, d)
		}
	}
	return others, ends
}

func parseMonthEnds(parts []string, day int, others, ends []string) (cron.Schedule, error) {
	if w := parts[day+2]; w != "*" && w != "?" {
		return nil, fmt.Errorf("%s is %s: write * as the last part", ends[0], monthEnds[ends[0]].what)
	}
	read := func(days string) (cron.Schedule, error) {
		parts[day] = days
		return cron.ParseStandard(strings.Join(parts, " "))
	}
	var all anyOf
	for _, name := range ends {
		end := monthEnds[name]
		s, err := read(end.among)
		if err != nil {
			return nil, err
		}
		all = append(all, monthEnd{among: s.(*cron.SpecSchedule), is: end.is})
	}
	if len(others) > 0 {
		s, err := read(strings.Join(others, ","))
		if err != nil {
			return nil, err
		}
		all = append(all, s)
	}
	return all, nil
}

// anyOf comes whenever one of its schedules does.
type anyOf []cron.Schedule

// Next is the first time after t.
func (a anyOf) Next(t time.Time) time.Time {
	var next time.Time
	for _, s := range a {
		if n := s.Next(t); !n.IsZero() && (next.IsZero() || n.Before(next)) {
			next = n
		}
	}
	return next
}

// monthEnd comes on one day of each month, which the lines the parser reads
// have no number for.
type monthEnd struct {
	among *cron.SpecSchedule // the days that may be it
	is    func(time.Time) bool
}

// Next is the first time after t.
func (m monthEnd) Next(t time.Time) time.Time {
	loc := m.among.Location
	if loc == time.Local { // no time zone in the line: the one of t
		loc = t.Location()
	}
	next := m.among.Next(t)
	for !next.IsZero() && !m.is(next.In(loc)) {
		next = m.among.Next(next)
	}
	return next
}

// lastOf is the last day of the month of t.
func lastOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC)
}

// endsMonth tells the last day of a month.
func endsMonth(t time.Time) bool { return t.Day() == lastOf(t).Day() }

// endsWeekdays tells the last day of a month from Monday to Friday.
func endsWeekdays(t time.Time) bool {
	last := lastOf(t)
	for last.Weekday() == time.Saturday || last.Weekday() == time.Sunday {
		last = last.AddDate(0, 0, -1)
	}
	return t.Day() == last.Day()
}
