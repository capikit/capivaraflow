package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// ParseSchedule reads when something runs, as people write it: a cron line
// (minute hour day month weekday), a time zone before it (CRON_TZ=Area/City)
// or a word (@daily, @every 1h). L as the day is the last one of the month,
// whichever that is, alone or with others (15,L). Whatever is typed gives a
// schedule or an error: every schedule of the server is read here.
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
		if others, ends := cutLastDay(parts[day]); ends {
			return parseMonthEnd(parts, day, others)
		}
	}
	return cron.ParseStandard(line)
}

// cutLastDay takes the L out of a list of days, and tells whether it was there.
func cutLastDay(days string) (others []string, ends bool) {
	for d := range strings.SplitSeq(days, ",") {
		if strings.EqualFold(d, "L") {
			ends = true
		} else {
			others = append(others, d)
		}
	}
	return others, ends
}

func parseMonthEnd(parts []string, day int, others []string) (cron.Schedule, error) {
	if w := parts[day+2]; w != "*" && w != "?" {
		return nil, errors.New("L is the last day of the month, on any day of the week: write * as the last part")
	}
	read := func(days string) (cron.Schedule, error) {
		parts[day] = days
		return cron.ParseStandard(strings.Join(parts, " "))
	}
	s, err := read("28-31")
	if err != nil {
		return nil, err
	}
	m := monthEnd{ends: s.(*cron.SpecSchedule)}
	if len(others) > 0 {
		if m.others, err = read(strings.Join(others, ",")); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// monthEnd comes on the last day of each month, which the lines the parser
// reads have no number for, and on the other days named with it.
type monthEnd struct {
	ends   *cron.SpecSchedule // the days that may be the last one, 28 to 31
	others cron.Schedule      // nil: none
}

// Next is the first time after t.
func (m monthEnd) Next(t time.Time) time.Time {
	loc := m.ends.Location
	if loc == time.Local { // no time zone in the line: the one of t
		loc = t.Location()
	}
	next := m.ends.Next(t)
	for !next.IsZero() && !endsMonth(next.In(loc)) {
		next = m.ends.Next(next)
	}
	if m.others != nil {
		if o := m.others.Next(t); !o.IsZero() && o.Before(next) {
			return o
		}
	}
	return next
}

// endsMonth tells the last day of a month.
func endsMonth(t time.Time) bool {
	return t.Day() == time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
