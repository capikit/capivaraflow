package ctl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// Conversations show each message's time and a line where the day changes.
func TestConversationDates(t *testing.T) {
	ref := time.Date(2026, 12, 19, 14, 40, 0, 0, time.Local)
	now = func() time.Time { return ref }
	defer func() { now = time.Now }()
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 5, 0, 0, time.Local) }
	for d, want := range map[int]string{19: "Today", 18: "Yesterday", 15: "Tuesday", 2: "Wed 2 Dec 2026"} {
		if got := dayName(at(d, 9)); got != want {
			t.Errorf("day %d: %q, want %q", d, got, want)
		}
	}
	if stamp(time.Time{}) != "     " || stamp(at(19, 9)) != "09:05" {
		t.Fatal("stamp")
	}
	text := func(s string) []byte { return []byte(`[{"type":"text","text":"` + s + `"}]`) }
	out := cliStdout(t, func() {
		printMessages([]domain.Message{
			{Role: "user", Parts: text("a"), CreatedAt: at(18, 9)},
			{Role: "assistant", Parts: text("b"), CreatedAt: at(18, 10)},
			{Role: "user", Parts: text("c"), CreatedAt: at(19, 9)},
			{Role: "user", Parts: text("d")},
		})
	})
	if strings.Count(out, "──") != 4 || !strings.Contains(out, "── Yesterday ──\n09:05 user:\na") ||
		!strings.Contains(out, "── Today ──\n09:05 user:\nc") {
		t.Fatalf("history:\n%s", out)
	}
	out = cliStdout(t, func() {
		var day dayLine
		for _, m := range []domain.RoomMessage{{AuthorName: "Ana", Text: "x", CreatedAt: at(19, 11)}} {
			day.print(m.CreatedAt)
			printRoomMessage(m)
		}
	})
	if !strings.Contains(out, "── Today ──\n11:05  Ana") {
		t.Fatalf("room:\n%s", out)
	}
}

// The history ends with the turns that did not end well: when and why.
func TestTroubledTurnsArePrinted(t *testing.T) {
	ref := time.Date(2026, 12, 19, 14, 40, 0, 0, time.Local)
	now = func() time.Time { return ref }
	defer func() { now = time.Now }()
	end := time.Date(2026, 12, 19, 14, 36, 0, 0, time.Local)
	out := cliStdout(t, func() {
		printTroubledTurns([]domain.AgentTurn{
			{Status: domain.TurnDone, StartedAt: end},
			{Status: domain.TurnStopped, StartedAt: end},
			{Status: domain.TurnFailed, Error: "the answer stopped coming", StartedAt: end.Add(-time.Hour), EndedAt: &end},
		})
	})
	want := "(Today 14:36: the assistant stopped: the answer stopped coming)\n(Today 14:36: stopped by a person)\n"
	if out != want {
		t.Fatalf("got:\n%s", out)
	}
}

// The time zone sent with a message is this machine's: from TZ, else from the
// link the system keeps, and none when neither says a real one.
func TestLocalZone(t *testing.T) {
	was := zoneLink
	t.Cleanup(func() { zoneLink = was })
	dir := t.TempDir()
	file := filepath.Join(dir, "zoneinfo", "America", "Sao_Paulo")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	zoneLink = filepath.Join(dir, "localtime")
	if err := os.Symlink(file, zoneLink); err != nil {
		t.Fatal(err)
	}
	for tz, want := range map[string]string{"": "America/Sao_Paulo", "Asia/Tokyo": "Asia/Tokyo", ":Europe/Lisbon": "Europe/Lisbon", "Nowhere/At_All": ""} {
		t.Setenv("TZ", tz)
		if got := localZone(); got != want {
			t.Errorf("TZ=%q: %q, want %q", tz, got, want)
		}
	}
	t.Setenv("TZ", "")
	zoneLink = filepath.Join(dir, "missing")
	if got := localZone(); got != "" {
		t.Errorf("without a link: %q", got)
	}
}
