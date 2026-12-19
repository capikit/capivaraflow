package ctl

import (
	"fmt"
	"time"
)

// now is the clock the dates of conversations are told against (a test
// sets it).
var now = time.Now

// stamp is the time a message was sent, in this machine's time zone: 14:40.
func stamp(t time.Time) string {
	if t.IsZero() {
		return "     "
	}
	return t.Local().Format("15:04")
}

// dayLine prints, like a messaging app, a line with the day before the first
// message of each day of a conversation: "── Today ──", "── Yesterday ──",
// "── Friday ──" within the last week, else "── Mon 2 Nov 2026 ──".
type dayLine struct{ last string }

func (d *dayLine) print(t time.Time) {
	if t.IsZero() {
		return
	}
	key := t.Local().Format("2006-01-02")
	if key == d.last {
		return
	}
	d.last = key
	fmt.Printf("── %s ──\n", dayName(t))
}

func dayName(t time.Time) string {
	n := now().Local()
	l := t.Local()
	days := int(time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.Local).Sub(
		time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.Local)).Hours() / 24)
	switch {
	case days == 0:
		return "Today"
	case days == 1:
		return "Yesterday"
	case days > 1 && days < 7:
		return l.Format("Monday")
	}
	return l.Format("Mon 2 Jan 2006")
}
