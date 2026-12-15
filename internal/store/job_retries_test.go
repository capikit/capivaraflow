package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"llmflow/internal/domain"
)

// Runs recorded before retries existed read back as attempt 1 of 1, and
// a restart drops the retry time of a failed attempt whose next attempt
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
	for _, c := range []string{"attempt", "attempts", "retry_of", "retry_at"} {
		if _, err := st.db.ExecContext(ctx, "ALTER TABLE job_runs DROP COLUMN "+c); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.db.ExecContext(ctx, `INSERT INTO job_runs (id, job_id, workspace_id, trigger, status, exit_code, error, output, started_at)
		VALUES ('old', 'j', 'ws', 'manual', 'success', 0, '', '', ?)`, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := addJobRetryColumns(ctx, st.db); err != nil {
		t.Fatal(err)
	}
	runs, err := st.JobRuns(ctx, "j", 10)
	if err != nil || len(runs) != 1 || runs[0].Attempt != 1 || runs[0].Attempts != 1 {
		t.Fatalf("old run: %+v %v", runs, err)
	}

	soon := time.Now().UTC().Add(time.Minute)
	first, _ := st.SaveJobRun(ctx, domain.JobRun{JobID: "j", WorkspaceID: "ws", Trigger: "manual", Status: "error", Attempt: 1, Attempts: 3, RetryAt: &soon})
	second, _ := st.SaveJobRun(ctx, domain.JobRun{JobID: "j", WorkspaceID: "ws", Trigger: "manual", Status: "error", Attempt: 2, Attempts: 3, RetryOf: first.ID, RetryAt: &soon,
		StartedAt: time.Now().UTC().Add(time.Second)})
	if err := st.FailRunningJobRuns(ctx); err != nil {
		t.Fatal(err)
	}
	runs, _ = st.JobRuns(ctx, "j", 10)
	got := map[string]domain.JobRun{}
	for _, r := range runs {
		got[r.ID] = r
	}
	if got[first.ID].RetryAt == nil || got[second.ID].RetryAt != nil || got[second.ID].RetryOf != first.ID || got[second.ID].Attempt != 2 {
		t.Fatalf("pending retries: %+v", runs)
	}
}
