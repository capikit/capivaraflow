package update

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// at is a time on Thursday 2026-12-17 (UTC).
func at(h, m int) time.Time { return time.Date(2026, 12, 17, h, m, 0, 0, time.UTC) }

// day is a time on another day of that week: 21 is Monday, 20 Sunday.
func day(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, time.UTC) }

func TestDecide(t *testing.T) {
	newer := &Release{Version: "v0.2.0"}
	daily := AutoSettings{Mode: ModeAuto, Schedule: "0 4 * * *"}
	base := AutoInput{Now: at(4, 0), Settings: daily, Current: "v0.1.0", Latest: newer, CanApply: true}
	weekly := func(in *AutoInput) { in.Settings.Schedule = "0 4 * * 1" } // Mondays at 04:00
	weekdays := func(in *AutoInput) { in.Settings.Schedule = "30 2 * * 1-5" }
	cases := []struct {
		name string
		edit func(*AutoInput)
		want string
	}{
		{"time not yet reached", func(in *AutoInput) { in.Now = at(3, 59) }, SkipNotYet},
		{"an hour after the time", func(in *AutoInput) { in.Now = at(5, 0) }, SkipNotYet},
		{"time reached with a newer release", func(*AutoInput) {}, Install},
		{"late in the window", func(in *AutoInput) { in.Now = at(4, 59) }, Install},
		{"same version already tried in this run", func(in *AutoInput) {
			in.Now = at(4, 30)
			in.Last = &AutoAttempt{Version: "v0.2.0", At: at(4, 0), Outcome: OutcomePending}
		}, SkipTriedToday},
		{"a restart inside the hour does not try again", func(in *AutoInput) {
			in.Now = at(4, 45)
			in.Last = &AutoAttempt{Version: "v0.2.0", At: at(4, 2), Outcome: OutcomeOK}
		}, SkipTriedToday},
		{"a restart inside the hour, not tried yet", func(in *AutoInput) { in.Now = at(4, 45) }, Install},
		{"same version tried in the previous run, still not installed", func(in *AutoInput) {
			in.Last = &AutoAttempt{Version: "v0.2.0", At: at(4, 0).AddDate(0, 0, -1), Outcome: OutcomePending}
		}, Install},
		{"a failed version is not retried", func(in *AutoInput) {
			in.Last = &AutoAttempt{Version: "v0.2.0", At: at(4, 0).AddDate(0, 0, -3), Outcome: OutcomeFailed}
		}, SkipFailed},
		{"a newer release after a failed one", func(in *AutoInput) {
			in.Latest = &Release{Version: "v0.3.0"}
			in.Last = &AutoAttempt{Version: "v0.2.0", At: at(4, 0).AddDate(0, 0, -3), Outcome: OutcomeFailed}
		}, Install},
		{"notify mode does nothing", func(in *AutoInput) { in.Settings.Mode = ModeNotify }, SkipNotify},
		{"empty mode is notify", func(in *AutoInput) { in.Settings.Mode = "" }, SkipNotify},
		{"not a service", func(in *AutoInput) { in.CanApply = false }, SkipNoService},
		{"up to date", func(in *AutoInput) { in.Current = "v0.2.0" }, SkipUpToDate},
		{"no release known", func(in *AutoInput) { in.Latest = nil }, SkipUpToDate},
		{"an update already asked for", func(in *AutoInput) { in.Pending = "v0.2.0" }, SkipPending},
		{"an invalid schedule installs nothing", func(in *AutoInput) { in.Settings.Schedule = "0 4 * *" }, SkipNotYet},

		{"weekly: not on a Thursday", weekly, SkipNotYet},
		{"weekly: Monday at the time", func(in *AutoInput) { weekly(in); in.Now = day(21, 4, 10) }, Install},
		{"weekly: Monday an hour later", func(in *AutoInput) { weekly(in); in.Now = day(21, 5, 0) }, SkipNotYet},
		{"weekly: tried last Monday, not installed", func(in *AutoInput) {
			weekly(in)
			in.Now = day(21, 4, 0)
			in.Last = &AutoAttempt{Version: "v0.2.0", At: day(14, 4, 0), Outcome: OutcomePending}
		}, Install},

		{"weekdays: Thursday", func(in *AutoInput) { weekdays(in); in.Now = at(2, 30) }, Install},
		{"weekdays: before the time", func(in *AutoInput) { weekdays(in); in.Now = at(2, 29) }, SkipNotYet},
		{"weekdays: Sunday", func(in *AutoInput) { weekdays(in); in.Now = day(20, 2, 40) }, SkipNotYet},

		{"midnight: just after", func(in *AutoInput) { in.Settings.Schedule = "0 0 * * *"; in.Now = at(0, 0) }, Install},
		{"midnight: the minute before", func(in *AutoInput) { in.Settings.Schedule = "0 0 * * *"; in.Now = at(23, 59) }, SkipNotYet},
		{"a window across midnight", func(in *AutoInput) {
			in.Settings = AutoSettings{Mode: ModeAuto, At: "23:30"}
			in.Now = at(0, 10)
		}, Install},
		{"a window across midnight on Monday only", func(in *AutoInput) {
			in.Settings.Schedule = "30 23 * * 0" // Sunday 23:30
			in.Now = day(21, 0, 10)              // Monday 00:10
		}, Install},

		{"old at-only setting: at the time", func(in *AutoInput) {
			in.Settings = AutoSettings{Mode: ModeAuto, At: "04:00"}
		}, Install},
		{"old at-only setting: outside the hour", func(in *AutoInput) {
			in.Settings = AutoSettings{Mode: ModeAuto, At: "04:00"}
			in.Now = at(6, 0)
		}, SkipNotYet},
		{"the schedule wins over at", func(in *AutoInput) {
			in.Settings = AutoSettings{Mode: ModeAuto, At: "06:00", Schedule: "0 4 * * *"}
		}, Install},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := base
			c.edit(&in)
			d := Decide(in)
			if d.Reason != c.want {
				t.Fatalf("got %q, want %q", d.Reason, c.want)
			}
			if (d.Version != "") != (c.want == Install) {
				t.Fatalf("version %q with reason %q", d.Version, d.Reason)
			}
		})
	}
}

func TestParseHHMM(t *testing.T) {
	for _, ok := range []string{"00:00", "04:00", "23:59", " 12:30 "} {
		if _, _, err := ParseHHMM(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "4:00", "24:00", "12:60", "12:5", "1200", "12:00:00", "ab:cd"} {
		if _, _, err := ParseHHMM(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestParseSchedule(t *testing.T) {
	for _, ok := range []string{"0 4 * * *", "30 2 * * 1-5", "0 4 * * 1,3,5", "0 4 1 * *", "*/15 * * * *", " 0  4 * * 0 "} {
		if _, err := ParseSchedule(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "@daily", "@every 1h", "0 4 * *", "0 4 * * * *", "60 4 * * *", "0 24 * * *", "0 4 * * 8", "a b c d e", "TZ=UTC\t0\t4\t*\t*"} {
		if _, err := ParseSchedule(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestAutoSettingsSchedule(t *testing.T) {
	s := AutoSettings{Mode: "AUTO", At: "05:15"}.Normalize()
	if s.Cron() != "15 5 * * *" || s.Filled().Schedule != "15 5 * * *" {
		t.Fatalf("at only: %+v %q", s, s.Cron())
	}
	s = AutoSettings{Mode: "auto", Schedule: " 0  4  * * 1 "}.Normalize()
	if s.Schedule != "0 4 * * 1" || s.At != "04:00" || s.Validate() != nil {
		t.Fatalf("schedule: %+v", s)
	}
	s = AutoSettings{Mode: "auto", Schedule: "*/30 * * * *", At: "02:00"}.Normalize()
	if s.At != "02:00" || s.Cron() != "*/30 * * * *" {
		t.Fatalf("schedule without one time: %+v", s)
	}
	if err := (AutoSettings{Mode: "auto", Schedule: "0 4 * *"}).Normalize().Validate(); err == nil {
		t.Fatal("a 4-field schedule was accepted")
	}
}

func TestNextAutoCheck(t *testing.T) {
	n, _ := NextAutoCheck(at(3, 0), AutoSettings{At: "04:00"})
	if !n.Equal(at(4, 0)) {
		t.Fatalf("before the time: %v", n)
	}
	n, _ = NextAutoCheck(at(5, 0), AutoSettings{At: "04:00"})
	if !n.Equal(at(4, 0).AddDate(0, 0, 1)) {
		t.Fatalf("after the time: %v", n)
	}
	n, _ = NextAutoCheck(at(5, 0), AutoSettings{Schedule: "0 4 * * 1"})
	if !n.Equal(day(21, 4, 0)) {
		t.Fatalf("weekly: %v", n)
	}
	runs, err := NextRuns("0 4 * * 1-5", at(5, 0), 3)
	if err != nil || len(runs) != 3 || !runs[0].Equal(day(18, 4, 0)) || !runs[1].Equal(day(21, 4, 0)) || !runs[2].Equal(day(22, 4, 0)) {
		t.Fatalf("weekdays: %v %v", runs, err)
	}
}

type fakeSource struct{ st Status }

func (f *fakeSource) Status(context.Context, bool) Status { return f.st }

// The scheduler with an injected clock and checker: it asks once, records
// the attempt, does not ask twice, and learns the outcome from the updater.
func TestAutoTick(t *testing.T) {
	ctx := context.Background()
	kv := map[string]string{}
	src := &fakeSource{st: Status{Current: "v0.1.0", Latest: &Release{Version: "v0.2.0"}, CanApply: true}}
	now := at(4, 1)
	var applied []string
	var audited []string
	fail := error(nil)
	a := &Auto{Source: src, Now: func() time.Time { return now },
		Get: func(_ context.Context, k string) (string, error) {
			if v, ok := kv[k]; ok {
				return v, nil
			}
			return "", errors.New("not found")
		},
		Set: func(_ context.Context, k, v string) error { kv[k] = v; return nil },
		Apply: func(_ context.Context, v string) (string, error) {
			applied = append(applied, v)
			return "b.tar.gz", fail
		},
		Audit: func(_ context.Context, action, _ string, _ map[string]any) { audited = append(audited, action) }}

	// notify by default: nothing happens
	if d := a.Tick(ctx); d.Reason != SkipNotify {
		t.Fatalf("default: %+v", d)
	}
	if _, err := a.Configure(ctx, AutoSettings{Mode: ModeAuto, At: "04:00"}); err != nil {
		t.Fatal(err)
	}
	if d := a.Tick(ctx); d.Reason != Install || len(applied) != 1 {
		t.Fatalf("first tick: %+v %v", d, applied)
	}
	now = now.Add(time.Minute)
	if d := a.Tick(ctx); d.Reason != SkipTriedToday || len(applied) != 1 {
		t.Fatalf("second tick: %+v %v", d, applied)
	}
	// the updater reports a failure and rolled back
	src.st.Last = &Result{Version: "v0.2.0", From: "v0.1.0", OK: false, Error: "no health", RolledBack: true, At: now}
	a.Tick(ctx)
	if l := a.Last(ctx); l == nil || l.Outcome != OutcomeFailed || !l.RolledBack {
		t.Fatalf("outcome: %+v", l)
	}
	now = now.AddDate(0, 0, 1)
	if d := a.Tick(ctx); d.Reason != SkipFailed || len(applied) != 1 {
		t.Fatalf("next day: %+v", d)
	}
	want := []string{"instance.update.auto", "instance.update.auto.failed"}
	if len(audited) != 2 || audited[0] != want[0] || audited[1] != want[1] {
		t.Fatalf("audit: %v", audited)
	}

	// a newer release that installs: the new server sees its own version
	src.st.Latest = &Release{Version: "v0.3.0"}
	if d := a.Tick(ctx); d.Reason != Install {
		t.Fatalf("v0.3.0: %+v", d)
	}
	src.st.Current = "v0.3.0"
	a.Tick(ctx)
	if l := a.Last(ctx); l.Outcome != OutcomeOK {
		t.Fatalf("installed: %+v", l)
	}

	// another backup under way (an update by hand): not a failure, tried again
	src.st.Latest = &Release{Version: "v0.3.5"}
	now = now.AddDate(0, 0, 1)
	fail = fmt.Errorf("the backup failed: %w", ErrBusy)
	if d := a.Tick(ctx); d.Reason != SkipBusy {
		t.Fatalf("busy: %+v", d)
	}
	if l := a.Last(ctx); l.Version != "v0.3.0" || l.Outcome != OutcomeOK {
		t.Fatalf("busy must leave the last attempt alone: %+v", l)
	}
	fail = nil
	now = now.Add(time.Minute)
	if d := a.Tick(ctx); d.Reason != Install {
		t.Fatalf("after busy: %+v", d)
	}
	src.st.Current = "v0.3.5"
	a.Tick(ctx)

	// an Apply that fails (the backup, say) is recorded and not retried
	src.st.Latest = &Release{Version: "v0.4.0"}
	now = now.AddDate(0, 0, 1)
	fail = errors.New("disk full")
	a.Tick(ctx)
	if l := a.Last(ctx); l.Outcome != OutcomeFailed || l.Error != "disk full" {
		t.Fatalf("apply failed: %+v", l)
	}
	now = now.AddDate(0, 0, 1)
	if d := a.Tick(ctx); d.Reason != SkipFailed {
		t.Fatalf("after a failed apply: %+v", d)
	}
	if a.Status(ctx).Last == nil {
		t.Fatal("a failure of a release not installed is shown")
	}
	// installed by hand since: the old failure is no longer shown
	src.st.Current = "v0.4.0"
	if l := a.Status(ctx).Last; l != nil {
		t.Fatalf("failure of an installed release still shown: %+v", l)
	}
}

func TestAutoSettingsPrecedence(t *testing.T) {
	ctx := context.Background()
	kv := map[string]string{}
	a := &Auto{Defaults: AutoSettings{Mode: "auto", At: "02:30"},
		Get: func(_ context.Context, k string) (string, error) { return kv[k], nil },
		Set: func(_ context.Context, k, v string) error { kv[k] = v; return nil }}
	if s, src := a.Settings(ctx); s.Mode != ModeAuto || s.At != "02:30" || s.Cron() != "30 2 * * *" || src != "config" {
		t.Fatalf("config: %+v %s", s, src)
	}
	// update.auto_schedule wins over update.auto_at
	a.Defaults.Schedule = "0 3 * * 6"
	if s, _ := a.Settings(ctx); s.Cron() != "0 3 * * 6" {
		t.Fatalf("config schedule: %+v", s)
	}
	if _, err := a.Configure(ctx, AutoSettings{Mode: "notify", At: "05:00"}); err != nil {
		t.Fatal(err)
	}
	if s, src := a.Settings(ctx); s.Mode != ModeNotify || s.At != "05:00" || s.Cron() != "0 5 * * *" || src != "panel" {
		t.Fatalf("panel: %+v %s", s, src)
	}
	// a stored setting from before schedules (only mode and at) still reads
	kv[SettingAuto] = `{"mode":"auto","at":"01:45"}`
	if s, src := a.Settings(ctx); s.Mode != ModeAuto || s.Cron() != "45 1 * * *" || src != "panel" {
		t.Fatalf("old stored setting: %+v %s", s, src)
	}
	if _, err := a.Configure(ctx, AutoSettings{Mode: "auto", Schedule: "0 4 * * 1-5"}); err != nil {
		t.Fatal(err)
	}
	if s, _ := a.Settings(ctx); s.Cron() != "0 4 * * 1-5" || s.At != "04:00" {
		t.Fatalf("schedule stored: %+v", s)
	}
	if _, err := a.Configure(ctx, AutoSettings{Mode: "auto", Schedule: "@daily"}); err == nil {
		t.Fatal("a descriptor was accepted")
	}
	if _, err := a.Configure(ctx, AutoSettings{Mode: "auto", At: "25:00"}); err == nil {
		t.Fatal("bad time accepted")
	}
	b := &Auto{Defaults: AutoSettings{Mode: "sometimes", At: "x"}}
	if s, _ := b.Settings(ctx); s.Mode != ModeNotify || s.At != DefaultAutoAt {
		t.Fatalf("bad config: %+v", s)
	}
}
