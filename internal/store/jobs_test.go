package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// A restart drops the retry time of a failed attempt whose next attempt
// never started, while a retry that did start keeps it.
func TestJobRunAttempts(t *testing.T) {
	st, err := Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	soon := time.Now().UTC().Add(time.Minute)
	first, _ := st.SaveJobRun(ctx, domain.JobRun{JobID: "j", WorkspaceID: "ws", Trigger: "manual", Status: "error", Attempt: 1, Attempts: 3, RetryAt: &soon})
	second, _ := st.SaveJobRun(ctx, domain.JobRun{JobID: "j", WorkspaceID: "ws", Trigger: "manual", Status: "error", Attempt: 2, Attempts: 3, RetryOf: first.ID, RetryAt: &soon,
		StartedAt: time.Now().UTC().Add(time.Second)})
	if err := st.FailRunningJobRuns(ctx); err != nil {
		t.Fatal(err)
	}
	runs, _ := st.JobRuns(ctx, "j", 10)
	got := map[string]domain.JobRun{}
	for _, r := range runs {
		got[r.ID] = r
	}
	if got[first.ID].RetryAt == nil || got[second.ID].RetryAt != nil || got[second.ID].RetryOf != first.ID || got[second.ID].Attempt != 2 {
		t.Fatalf("pending retries: %+v", runs)
	}

	// One run is read by itself, through its own job only.
	if r, err := st.JobRun(ctx, "j", second.ID); err != nil || r.RetryOf != first.ID {
		t.Errorf("one run: %+v, %v", r, err)
	}
	if _, err := st.JobRun(ctx, "other", second.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a run of another job: %v", err)
	}
}
