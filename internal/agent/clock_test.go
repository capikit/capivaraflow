package agent

import (
	"testing"
	"time"
)

// The moment is told on the clock of whoever writes; a time zone that is not
// one is not taken from the browser.
func TestClockOfWhoeverWrites(t *testing.T) {
	now := time.Date(2026, 3, 2, 1, 30, 0, 0, time.UTC)
	for zone, want := range map[string]string{
		"America/Sao_Paulo": "Sunday 2026-03-01 22:30 in the user's time zone, America/Sao_Paulo",
		"Asia/Tokyo":        "Monday 2026-03-02 10:30 in the user's time zone, Asia/Tokyo",
		"":                  "Monday 2026-03-02 01:30 UTC on the server's clock; the user's time zone is not known",
		"Local":             "Monday 2026-03-02 01:30 UTC on the server's clock; the user's time zone is not known",
		"../../etc/passwd":  "Monday 2026-03-02 01:30 UTC on the server's clock; the user's time zone is not known",
		"Nowhere/At_All":    "Monday 2026-03-02 01:30 UTC on the server's clock; the user's time zone is not known",
	} {
		r := &run{opts: Options{TimeZone: zone}}
		if got := r.clock(now); got != want {
			t.Errorf("%q: %s", zone, got)
		}
	}
}
