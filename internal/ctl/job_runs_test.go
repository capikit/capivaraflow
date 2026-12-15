package ctl

import (
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// Only a failed attempt whose next attempt has not started waits for a
// retry; it shows as retrying, with its attempt.
func TestWaitingRetries(t *testing.T) {
	at := time.Now()
	runs := []domain.JobRun{ // newest first
		{ID: "c", Status: "error", Attempt: 2, Attempts: 3, RetryOf: "a", RetryAt: &at},
		{ID: "b", Status: "error", Attempt: 1, Attempts: 1},
		{ID: "a", Status: "error", Attempt: 1, Attempts: 3, RetryAt: &at},
	}
	w := waitingRetries(runs)
	if !w["c"] || w["a"] || w["b"] || len(w) != 1 {
		t.Fatalf("waiting: %v", w)
	}
	if runStatus(runs[0], w["c"]) != "retrying" || runStatus(runs[2], w["a"]) != "error" {
		t.Fatal("status")
	}
	if attemptLabel(runs[0]) != "attempt 2/3" || attemptLabel(runs[1]) != "" {
		t.Fatalf("labels: %q %q", attemptLabel(runs[0]), attemptLabel(runs[1]))
	}
}
