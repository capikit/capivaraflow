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

func FuzzParseSchedule(f *testing.F) {
	for _, s := range []string{"0 3 * * *", "TZ=X", "CRON_TZ=UTC 0 3 * * *", "@every 1h", "*/5 1-3 1,2 JAN MON", "@daily"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		if s, err := ParseSchedule(line); err == nil && s == nil {
			t.Errorf("%q: no schedule and no error", line)
		}
	})
}
