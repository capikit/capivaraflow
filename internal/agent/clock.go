package agent

import (
	"time"
)

// zone is the time zone of whoever writes, when the browser or the terminal
// told a real one.
func (r *run) zone() (*time.Location, bool) {
	name := r.opts.TimeZone
	if name == "" || name == "Local" || len(name) > 64 {
		return nil, false
	}
	loc, err := time.LoadLocation(name)
	return loc, err == nil
}

// clock is the moment, for the context note: on the clock of whoever writes,
// so that "tomorrow at 8" is theirs and not the server's.
func (r *run) clock(now time.Time) string {
	const moment = "Monday 2006-01-02 15:04"
	if loc, ok := r.zone(); ok {
		return now.In(loc).Format(moment) + " in the user's time zone, " + loc.String()
	}
	return now.Format(moment+" MST") + " on the server's clock; the user's time zone is not known"
}
