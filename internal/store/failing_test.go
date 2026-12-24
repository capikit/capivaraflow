package store

import (
	"context"
	"strings"
	"testing"

	"capivaraflow/internal/domain"
)

func TestFailureStreak(t *testing.T) {
	st := fileStore(t)
	ctx := context.Background()
	v1, v2 := "v1", "v2"
	add := func(version *string, mode domain.ExecMode, start string, status domain.ExecStatus, msg string) string {
		t.Helper()
		ex := &domain.Execution{WorkspaceID: "w", WorkflowID: "wf", VersionID: version, Mode: mode, StartNode: start}
		if err := st.CreateExecution(ctx, ex); err != nil {
			t.Fatal(err)
		}
		if status != domain.StatusQueued {
			if err := st.FinishExecution(ctx, ex.ID, status, msg, now()); err != nil {
				t.Fatal(err)
			}
		}
		return ex.ID
	}
	want := func(what, start string, runs int) Failing {
		t.Helper()
		f, err := st.FailureStreak(ctx, "wf", "v1", start)
		if err != nil || f.Runs != runs {
			t.Fatalf("%s: %+v %v, want %d", what, f, err, runs)
		}
		return f
	}
	want("no runs", "", 0)
	add(&v1, domain.ModeSchedule, "a", domain.StatusError, "one")
	add(&v1, domain.ModeSchedule, "a", domain.StatusError, "two")
	add(nil, domain.ModeManual, "", domain.StatusError, "a test in the editor")
	add(&v2, domain.ModeSchedule, "a", domain.StatusError, "another version")
	add(&v1, domain.ModeSchedule, "a", domain.StatusCanceled, "")
	last := add(&v1, domain.ModeSchedule, "a", domain.StatusError, strings.Repeat("é", 400))
	add(&v1, domain.ModeSchedule, "a", domain.StatusQueued, "")
	f := want("two and one", "", 3)
	if f.ExecutionID != last || len([]rune(f.Error)) != maxFailingError+1 || !f.Since.Before(f.LastAt) {
		t.Errorf("%+v", f)
	}
	want("the schedule", "a", 3)
	want("another schedule", "b", 0)

	if got := st.FailingOf(ctx, "wf", true, &v1); got == nil || got.Runs != 3 {
		t.Errorf("not shown: %+v", got)
	}
	if st.FailingOf(ctx, "wf", false, &v1) != nil || st.FailingOf(ctx, "wf", true, nil) != nil || st.FailingOf(ctx, "wf", true, &v2) != nil {
		t.Error("shown for an inactive, unpublished or barely failing workflow")
	}

	// A webhook run that works says nothing about the schedule.
	add(&v1, domain.ModeWebhook, "hook", domain.StatusSuccess, "")
	want("the workflow", "", 0)
	want("its schedule", "a", 3)
	// A test that works does.
	add(nil, domain.ModeManual, "", domain.StatusSuccess, "")
	want("after a test", "a", 0)
	add(&v1, domain.ModeSchedule, "a", domain.StatusError, "again")
	want("from the start", "a", 1)
}
