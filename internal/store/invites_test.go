package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// An invite creates one account with its own workspace, once; the system
// workspace belongs to instance administrators and nobody else.
func TestInviteOnceAndSystemWorkspace(t *testing.T) {
	ctx := context.Background()
	st, err := Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	admin := &domain.User{Email: "a@x.test", Name: "A", PasswordHash: "x"}
	if _, err := st.Bootstrap(ctx, admin, "Mine"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateInvite(ctx, "h1", "Mom", admin.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateInvite(ctx, "old", "Late", admin.ID, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	mom := &domain.User{Email: "m@x.test", Name: "M", PasswordHash: "x"}
	if err := st.AcceptInvite(ctx, "h1", mom, "Hers"); err != nil {
		t.Fatal(err)
	}
	if err := st.AcceptInvite(ctx, "h1", &domain.User{Email: "z@x.test", Name: "Z", PasswordHash: "x"}, "Z"); err != domain.ErrNotFound {
		t.Fatalf("a used invite worked again: %v", err)
	}
	if err := st.AcceptInvite(ctx, "old", &domain.User{Email: "l@x.test", Name: "L", PasswordHash: "x"}, "L"); err != domain.ErrNotFound {
		t.Fatalf("an expired invite worked: %v", err)
	}
	if _, err := st.UserByEmail(ctx, "z@x.test"); err == nil {
		t.Fatal("the refused account was created")
	}
	wss, _ := st.UserWorkspaces(ctx, mom.ID)
	if len(wss) != 1 || wss[0].Name != "Hers" || wss[0].Role != domain.RoleOwner {
		t.Fatalf("workspaces of the invited user: %+v", wss)
	}
	mine, _ := st.UserWorkspaces(ctx, admin.ID)
	if _, err := st.MemberRole(ctx, mine[0].ID, mom.ID); err == nil {
		t.Fatal("the invited user got into the administrator's workspace")
	}
	if err := st.EnsureSystemWorkspace(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureSystemWorkspace(ctx); err != nil {
		t.Fatalf("second call: %v", err)
	}
	if r, err := st.MemberRole(ctx, domain.SystemWorkspaceID, admin.ID); err != nil || r != domain.RoleOwner {
		t.Fatalf("administrator in the system workspace: %v %v", r, err)
	}
	if _, err := st.MemberRole(ctx, domain.SystemWorkspaceID, mom.ID); err == nil {
		t.Fatal("a regular user sees the system workspace")
	}
}
