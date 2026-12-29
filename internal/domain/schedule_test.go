package domain

import (
	"strings"
	"testing"
	"time"
)

// Whatever a person types as a schedule gives a schedule or an error.
func TestParseSchedule(t *testing.T) {
	at := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	for line, next := range map[string]string{
		"0 3 * * *":                "",
		" 30 9 * * 1-5 ":           "",
		"CRON_TZ=UTC 0 3 * * *":    "2030-01-01T03:00:00Z",
		"TZ=Asia/Tokyo 0 12 * * *": "2030-01-01T03:00:00Z",
		"@daily":                   "",
		"@every 90m":               "",
	} {
		s, err := ParseSchedule(line)
		if err != nil {
			t.Errorf("%q: %v", line, err)
			continue
		}
		if got := s.Next(at).UTC().Format(time.RFC3339); next != "" && got != next {
			t.Errorf("%q comes at %s, want %s", line, got, next)
		}
	}
	for _, line := range []string{"", "  ", "TZ=X", "CRON_TZ=UTC", "TZ=", "CRON_TZ=UTC ", "TZ=UTC\t0\t3\t*\t*\t*", "TZ=Nowhere/Here 0 3 * * *",
		"TZ= ", "0 3 * *", "61 * * * *", "* * * * * *", "*/0 * * * *", "@", "@every", "@every soon", "every day", "- - - - -"} {
		if s, err := ParseSchedule(line); err == nil {
			t.Errorf("%q was taken for a schedule: %+v", line, s)
		}
	}
	if _, err := ParseSchedule("CRON_TZ=America/Sao_Paulo"); err == nil || !strings.Contains(err.Error(), "write the times after it") {
		t.Errorf("only a time zone: %v", err)
	}
	j := Job{Name: "copy", Image: "alpine:3.20", Schedule: "TZ=X"}
	if err := j.Normalize(); err == nil || !strings.Contains(err.Error(), "cron") {
		t.Errorf("a job with only a time zone: %v", err)
	}
}

// The last day of a month is the 28th, 29th, 30th or 31st: "every month end" is
// one line, with L as the day. The last one from Monday to Friday, when people
// are paid and reports are due, is LW.
func TestParseScheduleOfTheLastDayOfTheMonth(t *testing.T) {
	times := func(line string, from time.Time, n int) string {
		t.Helper()
		s, err := ParseSchedule(line)
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		var out []string
		for range n {
			from = s.Next(from)
			out = append(out, from.Format("2006-01-02 15:04"))
		}
		return strings.Join(out, ", ")
	}
	utc := func(y int, m time.Month, d, h int) time.Time { return time.Date(y, m, d, h, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		line string
		from time.Time
		want string
	}{
		{"0 18 L * *", utc(2026, 12, 29, 9), "2026-12-31 18:00, 2027-01-31 18:00, 2027-02-28 18:00, 2027-03-31 18:00, 2027-04-30 18:00"},
		{"0 18 L * *", utc(2028, 1, 31, 18), "2028-02-29 18:00, 2028-03-31 18:00"}, // a leap year, from the very moment of a run
		{"0 18 l * ?", utc(2027, 2, 1, 0), "2027-02-28 18:00, 2027-03-31 18:00"},
		{"0 7 15,L * *", utc(2027, 2, 1, 0), "2027-02-15 07:00, 2027-02-28 07:00, 2027-03-15 07:00"},
		{"0 7 L,28 2 *", utc(2027, 1, 1, 0), "2027-02-28 07:00, 2028-02-28 07:00, 2028-02-29 07:00"}, // the same day said twice comes once
		{"0 7 30,L 2 *", utc(2027, 1, 1, 0), "2027-02-28 07:00, 2028-02-29 07:00"},                   // a day February does not have
		{"0 0,12 L JUN *", utc(2027, 1, 1, 0), "2027-06-30 00:00, 2027-06-30 12:00, 2028-06-30 00:00"},
		{"*/30 23 L * *", utc(2027, 1, 1, 0), "2027-01-31 23:00, 2027-01-31 23:30, 2027-02-28 23:00"},
		// A Thursday, then months that end on a Sunday, on a Sunday the 28th, on a Wednesday and on a Friday.
		{"0 18 LW * *", utc(2026, 12, 29, 9), "2026-12-31 18:00, 2027-01-29 18:00, 2027-02-26 18:00, 2027-03-31 18:00, 2027-04-30 18:00"},
		{"0 18 LW * *", utc(2027, 1, 29, 18), "2027-02-26 18:00"},                                     // the weekend that ends the month is over for it
		{"0 18 lw 7,8 ?", utc(2027, 7, 1, 0), "2027-07-30 18:00, 2027-08-31 18:00, 2028-07-31 18:00"}, // a Saturday the 31st
		{"0 9 LW 2 *", utc(2028, 1, 1, 0), "2028-02-29 09:00, 2029-02-28 09:00, 2030-02-28 09:00, 2031-02-28 09:00, 2032-02-27 09:00"},
		{"0 7 15,LW * *", utc(2027, 2, 1, 0), "2027-02-15 07:00, 2027-02-26 07:00, 2027-03-15 07:00"},
		{"0 7 L,LW * *", utc(2027, 1, 1, 0), "2027-01-29 07:00, 2027-01-31 07:00, 2027-02-26 07:00, 2027-02-28 07:00, 2027-03-31 07:00, 2027-04-30 07:00"},
	} {
		if got := times(c.line, c.from, strings.Count(c.want, ",")+1); got != c.want {
			t.Errorf("%q comes at\n     %s\nwant %s", c.line, got, c.want)
		}
	}
	// The month ends by the clock the line is read in: at 22:00 of the 31st in
	// São Paulo it is the 1st in UTC already.
	want := "2027-02-01 01:00, 2027-03-01 01:00"
	if got := times("CRON_TZ=America/Sao_Paulo 0 22 L * *", utc(2027, 1, 5, 0), 2); got != want {
		t.Errorf("with a time zone: %s, want %s", got, want)
	}
	sp, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	if got := times("0 22 L * *", utc(2027, 1, 5, 0).In(sp), 1); got != "2027-01-31 22:00" {
		t.Errorf("on the clock of the time asked about: %s", got)
	}
	// And so does the week: at 22:00 of a Friday it is Saturday in UTC.
	if got := times("CRON_TZ=America/Sao_Paulo 0 22 LW * *", utc(2027, 1, 5, 0), 1); got != "2027-01-30 01:00" {
		t.Errorf("the last weekday with a time zone: %s", got)
	}
	if got := times("0 22 LW * *", utc(2027, 1, 5, 0).In(sp), 1); got != "2027-01-29 22:00" {
		t.Errorf("the last weekday on the clock of the time asked about: %s", got)
	}
	for line, why := range map[string]string{
		"0 18 L * 1":      "on any day of the week",
		"0 18 L 13 *":     "above maximum",
		"0 18 40,L * *":   "above maximum",
		"0 18 L-2 * *":    "parse",
		"0 18 LW * 1-5":   "LW is the last day of the month from Monday to Friday: write *",
		"0 18 LW 13 *":    "above maximum",
		"0 18 40,LW * *":  "above maximum",
		"0 18 15W * *":    "parse",
		"0 18 WL * *":     "parse",
		"0 L * * *":       "parse",
		"@every 1h L * *": "",
		"L":               "",
	} {
		if s, err := ParseSchedule(line); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%q: %+v, %v; want an error with %q", line, s, err, why)
		}
	}
}

func FuzzParseSchedule(f *testing.F) {
	for _, s := range []string{"0 3 * * *", "TZ=X", "CRON_TZ=UTC 0 3 * * *", "@every 1h", "*/5 1-3 1,2 JAN MON", "@daily", "0 18 L * *", "TZ=UTC 0 7 15,L 2 ?", "0 18 LW * *"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		if s, err := ParseSchedule(line); err == nil && s == nil {
			t.Errorf("%q: no schedule and no error", line)
		}
	})
}
