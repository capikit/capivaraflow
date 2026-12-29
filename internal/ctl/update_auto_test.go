package ctl

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestUpdateAutoSetsTheServer(t *testing.T) {
	saved := map[string]string{"mode": "notify", "at": "04:00"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/update/auto" {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &saved)
		}
		_ = json.NewEncoder(w).Encode(saved)
	}))
	defer srv.Close()
	c, err := NewClient(Settings{Server: srv.URL, Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	_, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = old }()
	run := func(value, days string) {
		t.Helper()
		if err := autoUpdate(context.Background(), c, value, days); err != nil {
			t.Fatalf("%q %q: %v", value, days, err)
		}
	}
	run("05:30", "")
	if saved["mode"] != "auto" || saved["schedule"] != "30 5 * * *" {
		t.Fatalf("auto at 05:30 not sent as every day: %v", saved)
	}
	run("04:00", "mon-fri")
	if saved["schedule"] != "0 4 * * 1-5" {
		t.Fatalf("weekdays: %v", saved)
	}
	run("04:00", "mon,wed,fri")
	if saved["schedule"] != "0 4 * * 1,3,5" {
		t.Fatalf("a list of days: %v", saved)
	}
	run("04:00", "sat")
	if saved["schedule"] != "0 4 * * 6" {
		t.Fatalf("one day: %v", saved)
	}
	run("0 4 * * 1", "")
	if saved["mode"] != "auto" || saved["schedule"] != "0 4 * * 1" {
		t.Fatalf("a cron line: %v", saved)
	}
	run(" OFF ", "")
	if saved["mode"] != "notify" || saved["schedule"] != "0 4 * * 1" {
		t.Fatalf("off must keep the schedule and only notify: %v", saved)
	}
	for _, bad := range [][2]string{{"4:00", ""}, {"04:00", "funday"}, {"0 4 * * 1", "mon"}, {"show", "mon"}} {
		if err := autoUpdate(context.Background(), c, bad[0], bad[1]); err == nil {
			t.Errorf("%q %q accepted", bad[0], bad[1])
		}
	}
}

func TestScheduleWords(t *testing.T) {
	for in, want := range map[string]string{
		"mon-fri": "1-5", "fri-mon": "0,1,5,6", "mon,wed,fri": "1,3,5", "sat": "6", "sun": "0",
		"weekends": "0,6", "": "*", "mon-sun": "*", "Monday,tuesday": "1,2", "7": "0",
	} {
		if got, err := cronDays(in); err != nil || got != want {
			t.Errorf("cronDays(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for in, want := range map[string]string{
		"0 4 * * *":     "every day at 04:00",
		"30 2 * * 1-5":  "on weekdays (Monday to Friday) at 02:30",
		"0 4 * * 1":     "every Monday at 04:00",
		"0 4 * * 1,3,5": "every Monday, Wednesday and Friday at 04:00",
		"0 0 * * 0,6":   "every Sunday and Saturday at 00:00",
		"15 3 1 * *":    "on day 1 of every month at 03:15",
		"15 3 L * *":    "on the last day of every month at 03:15",
		"15 3 LW * *":   "on the last weekday (Monday to Friday) of every month at 03:15",
		"*/15 * * * *":  `on the cron schedule "*/15 * * * *"`,
	} {
		if got := describeSchedule(in); got != want {
			t.Errorf("describeSchedule(%q) = %q; want %q", in, got, want)
		}
	}
	if got := sayWhen("2026-12-21T04:00:00-03:00"); got != "Mon 21 Dec 04:00" {
		t.Errorf("sayWhen: %q", got)
	}
}
