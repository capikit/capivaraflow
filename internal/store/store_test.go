package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st
}

// seed makes an administrator with a workspace.
func seed(t *testing.T, st *Store) (domain.User, domain.Workspace) {
	t.Helper()
	u := &domain.User{Email: "ana@x.test", Name: "Ana", PasswordHash: "x"}
	ws, err := st.Bootstrap(context.Background(), u, "Home")
	if err != nil {
		t.Fatal(err)
	}
	return *u, ws
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestSessions(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	u, _ := seed(t, st)
	must(t, st.CreateSession(ctx, "s1", u.ID, strings.Repeat("a", 300), time.Now().Add(time.Hour)))
	must(t, st.CreateSession(ctx, "s2", u.ID, "b", time.Now().Add(time.Hour)))
	must(t, st.CreateSession(ctx, "old", u.ID, "c", time.Now().Add(-time.Minute)))
	if got, err := st.SessionUser(ctx, "s1"); err != nil || got.ID != u.ID {
		t.Fatalf("session user: %v %v", got, err)
	}
	if _, err := st.SessionUser(ctx, "old"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("an expired session must not sign in: %v", err)
	}
	if _, err := st.SessionUser(ctx, "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown session: %v", err)
	}
	must(t, st.PurgeExpiredSessions(ctx))
	must(t, st.DeleteOtherSessions(ctx, u.ID, "s1"))
	if _, err := st.SessionUser(ctx, "s2"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("the other session should be gone")
	}
	if _, err := st.CreateAPIKey(ctx, u.ID, "k", "pre", "hash", []string{"api"}, false); err != nil {
		t.Fatal(err)
	}
	must(t, st.SignOutEverywhere(ctx, u.ID))
	if _, err := st.SessionUser(ctx, "s1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("signing out everywhere keeps a session")
	}
	if keys, _ := st.ListAPIKeys(ctx, u.ID); len(keys) != 0 {
		t.Fatalf("signing out everywhere keeps keys: %v", keys)
	}
}

func TestAPIKeys(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	u, _ := seed(t, st)
	k, err := st.CreateAPIKey(ctx, u.ID, "laptop", "cf_ab", "h1", []string{"api", "mcp"}, true)
	must(t, err)
	keys, err := st.ListAPIKeys(ctx, u.ID)
	if err != nil || len(keys) != 1 || keys[0].Name != "laptop" || !keys[0].ReadOnly || !keys[0].Allows("mcp") {
		t.Fatalf("list: %+v %v", keys, err)
	}
	if got, err := st.APIKeyOf(ctx, u.ID, k.ID); err != nil || got.ID != k.ID {
		t.Fatalf("key of: %v %v", got, err)
	}
	if _, err := st.APIKeyOf(ctx, "someone-else", k.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("another person's key: %v", err)
	}
	if who, key, err := st.APIKeyUser(ctx, "h1"); err != nil || who.ID != u.ID || key.ID != k.ID {
		t.Fatalf("key user: %v %v %v", who, key, err)
	}
	if _, _, err := st.APIKeyUser(ctx, "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown key: %v", err)
	}
	must(t, st.DeleteAPIKey(ctx, "someone-else", k.ID))
	if keys, _ := st.ListAPIKeys(ctx, u.ID); len(keys) != 1 {
		t.Fatal("somebody else deleted the key")
	}
	must(t, st.DeleteAPIKey(ctx, u.ID, k.ID))
	if keys, _ := st.ListAPIKeys(ctx, u.ID); len(keys) != 0 {
		t.Fatal("key still listed")
	}
}

func TestAuditFilters(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	u, ws := seed(t, st)
	p := &domain.Project{WorkspaceID: ws.ID, Name: "Ops"}
	must(t, st.CreateProject(ctx, p))
	wf := &domain.Workflow{WorkspaceID: ws.ID, ProjectID: p.ID, Name: "Daily report", CreatedBy: u.ID}
	must(t, st.CreateWorkflow(ctx, wf))
	must(t, st.Audit(ctx, domain.AuditEvent{WorkspaceID: ws.ID, UserID: u.ID, Action: "workflow.update", WorkflowID: wf.ID, Target: wf.ID}))
	must(t, st.Audit(ctx, domain.AuditEvent{WorkspaceID: ws.ID, Actor: domain.ActorWorkflow, Action: "table.insert", WorkflowID: wf.ID}))
	must(t, st.Audit(ctx, domain.AuditEvent{WorkspaceID: ws.ID, UserID: u.ID, Action: "infra.apply", TargetName: strings.Repeat("n", 300)}))

	all, err := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: ws.ID})
	if err != nil || len(all) != 3 {
		t.Fatalf("all: %d %v", len(all), err)
	}
	byWF, _ := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: ws.ID, WorkflowID: wf.ID, Limit: 5000})
	if len(byWF) != 2 || byWF[0].ProjectID != p.ID {
		t.Fatalf("by workflow: %+v", byWF)
	}
	var upd domain.AuditEvent
	for _, e := range byWF {
		if e.Action == "workflow.update" {
			upd = e
		}
	}
	if upd.TargetName != "Daily report" || upd.UserName != "Ana" {
		t.Fatalf("the workflow's name and the user's name are filled in: %+v", upd)
	}
	if got, _ := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: ws.ID, ProjectID: p.ID}); len(got) != 2 {
		t.Fatalf("by project: %d", len(got))
	}
	if got, _ := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: ws.ID, Actor: domain.ActorWorkflow}); len(got) != 1 || got[0].Details["workflow"] != "Daily report" {
		t.Fatalf("by actor: %+v", got)
	}
	if got, _ := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: ws.ID, ActionPrefix: "infra."}); len(got) != 1 || len(got[0].TargetName) != 200 {
		t.Fatalf("by action: %+v", got)
	}
	if got, _ := st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: ws.ID, Before: time.Now().Add(-time.Hour)}); len(got) != 0 {
		t.Fatalf("before: %d", len(got))
	}
}

func TestWorkspacesAndMembers(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	u, home := seed(t, st)
	other := &domain.User{Email: "bia@x.test", Name: "Bia", PasswordHash: "x"}
	must(t, st.CreateUser(ctx, other))
	team, err := st.CreateWorkspace(ctx, "Team", u.ID)
	must(t, err)
	must(t, st.UpsertMember(ctx, team.ID, other.ID, domain.RoleEditor))
	must(t, st.UpsertMember(ctx, team.ID, other.ID, domain.RoleViewer))
	if role, err := st.MemberRole(ctx, team.ID, other.ID); err != nil || role != domain.RoleViewer {
		t.Fatalf("role: %v %v", role, err)
	}
	if members, err := st.ListMembers(ctx, team.ID); err != nil || len(members) != 2 {
		t.Fatalf("members: %v %v", members, err)
	}
	if mine, err := st.UserWorkspaces(ctx, u.ID); err != nil || len(mine) != 2 {
		t.Fatalf("workspaces of the owner: %v %v", mine, err)
	}
	must(t, st.RemoveMember(ctx, team.ID, other.ID))
	if _, err := st.MemberRole(ctx, team.ID, other.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("removed member: %v", err)
	}
	if err := st.RemoveMember(ctx, team.ID, other.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("removing twice: %v", err)
	}
	// The owner stays the owner, whatever is asked about them as a member.
	for _, err := range []error{st.UpsertMember(ctx, team.ID, u.ID, domain.RoleViewer), st.RemoveMember(ctx, team.ID, u.ID)} {
		if !errors.Is(err, domain.ErrOwner) {
			t.Errorf("a change aimed at the owner: %v", err)
		}
	}
	if role, err := st.MemberRole(ctx, team.ID, u.ID); err != nil || role != domain.RoleOwner {
		t.Fatalf("the owner's role: %v %v", role, err)
	}
	must(t, st.EnsureSystemWorkspace(ctx))
	must(t, st.EnsureSystemWorkspace(ctx))
	sys, err := st.SystemWorkspace(ctx)
	if err != nil || !sys.System {
		t.Fatalf("system workspace: %v %v", sys, err)
	}
	names, err := st.WorkspaceNames(ctx)
	if err != nil || names[home.ID] != "Home" || names[team.ID] != "Team" {
		t.Fatalf("names: %v %v", names, err)
	}
	if all, err := st.AllWorkspaces(ctx); err != nil || len(all) != 3 || all[0].ID != home.ID {
		t.Fatalf("all, oldest first: %v %v", all, err)
	}
	if _, err := st.Bootstrap(ctx, &domain.User{Email: "c@x.test", Name: "C", PasswordHash: "x"}, "Again"); err == nil {
		t.Fatal("a second bootstrap must be refused")
	}
}

func TestSettingsProvidersAndWorkflowBits(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	u, ws := seed(t, st)
	if v, err := st.Setting(ctx, "theme"); !errors.Is(err, domain.ErrNotFound) || v != "" {
		t.Fatalf("missing setting: %q %v", v, err)
	}
	must(t, st.SetSetting(ctx, "theme", "dark"))
	must(t, st.SetSetting(ctx, "theme", "light"))
	if v, _ := st.Setting(ctx, "theme"); v != "light" {
		t.Fatalf("setting: %q", v)
	}

	p := &domain.LLMProvider{WorkspaceID: ws.ID, Kind: "ollama", Name: "Local", APIKey: []byte("sealed")}
	must(t, st.CreateProvider(ctx, p))
	p.Name, p.APIKey = "Desk", nil
	must(t, st.UpdateProvider(ctx, *p))
	list, err := st.ListProviders(ctx, ws.ID)
	if err != nil || len(list) != 1 || list[0].Name != "Desk" || string(list[0].APIKey) != "sealed" {
		t.Fatalf("a nil key keeps the stored one: %+v %v", list, err)
	}

	wf := &domain.Workflow{WorkspaceID: ws.ID, Name: "On error", CreatedBy: u.ID}
	must(t, st.CreateWorkflow(ctx, wf))
	must(t, st.SetErrorWorkflow(ctx, wf.ID, "handler"))
	if got, _ := st.Workflow(ctx, ws.ID, wf.ID); got.ErrorWorkflowID != "handler" {
		t.Fatalf("error workflow: %q", got.ErrorWorkflowID)
	}

	// A list of workflows says what starts each before what it does.
	step := func(id, typ string) domain.Node { return domain.Node{ID: id, Name: id, Type: typ} }
	busy := &domain.Workflow{WorkspaceID: ws.ID, Name: "Busy", CreatedBy: u.ID, Graph: domain.Graph{Nodes: []domain.Node{step("a", "http.request"), step("b", "core.set"),
		step("c", "core.if"), step("d", "core.set"), step("e", "table.insert"), step("f", "core.text"), step("g", "core.html"), step("h", "trigger.called"), step("i", "trigger.schedule")}}}
	must(t, st.CreateWorkflow(ctx, busy))
	flows, err := st.ListWorkflows(ctx, ws.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range flows {
		if want := []string{"trigger.called", "trigger.schedule", "http.request", "core.set", "core.if", "table.insert"}; w.Name == "Busy" && !slices.Equal(w.NodeTypes, want) {
			t.Errorf("the steps listed: %v", w.NodeTypes)
		}
	}

	applied, pending, err := st.MigrationStatus(ctx)
	if err != nil || len(applied) == 0 || len(pending) != 0 {
		t.Fatalf("status: %v %v %v", applied, pending, err)
	}
	if err := st.SetProject(ctx, "spaceship", ws.ID, "x", ""); err == nil {
		t.Fatal("an unknown kind must be refused")
	}
}

func TestVolumesAndProjects(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	_, ws := seed(t, st)
	must(t, st.ClaimVolumes(ctx, ws.ID, []string{"data", "/srv/host-path", ""}))
	if names, _ := st.Volumes(ctx, ws.ID); len(names) != 1 || names[0] != "data" {
		t.Fatalf("host paths are not volumes: %v", names)
	}
	if err := st.ClaimVolumes(ctx, "another-workspace", []string{"data"}); err == nil {
		t.Fatal("a volume name of another workspace must be refused")
	}
	if entries, err := st.VolumeEntries(ctx, ws.ID); err != nil || len(entries) != 1 {
		t.Fatalf("entries: %v %v", entries, err)
	}
	p := &domain.Project{WorkspaceID: ws.ID, Name: "Data"}
	must(t, st.CreateProject(ctx, p))
	must(t, st.SetProject(ctx, "volume", ws.ID, "data", p.ID))
	// Projects count volume, domain, secret and config resources.
	for _, kind := range []string{"volume", "secret", "config", "domain"} {
		if _, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: ws.ID, ProjectID: p.ID, Kind: kind, Name: "in-" + kind, Spec: []byte("{}")}); err != nil {
			t.Fatal(err)
		}
	}
	if c, err := st.CountInProject(ctx, ws.ID, p.ID); err != nil || c.Volumes != 1 || c.Domains != 1 || c.Other != 2 || c.Infra() != 4 {
		t.Fatalf("counts: %+v %v", c, err)
	}
	must(t, st.SetProject(ctx, "volume", ws.ID, "data", ""))
	if entries, _ := st.VolumeEntries(ctx, ws.ID); entries[0].ProjectID != "" {
		t.Fatalf("out of the project: %+v", entries)
	}
	if err := st.SetProject(ctx, "volume", ws.ID, "missing", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("moving a missing volume: %v", err)
	}
	must(t, st.ForgetVolume(ctx, ws.ID, "data"))
	if err := st.ForgetVolume(ctx, ws.ID, "data"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("forgetting twice: %v", err)
	}
}

// Every query reports the database's error instead of an empty answer.
func TestClosedDatabase(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	u, ws := seed(t, st)
	st.Close()
	errs := map[string]error{}
	_, errs["Bootstrap"] = st.Bootstrap(ctx, &domain.User{Email: "z@x.test"}, "W")
	_, errs["CreateWorkspace"] = st.CreateWorkspace(ctx, "W", u.ID)
	errs["EnsureSystemWorkspace"] = st.EnsureSystemWorkspace(ctx)
	_, errs["WorkspaceNames"] = st.WorkspaceNames(ctx)
	_, errs["UserWorkspaces"] = st.UserWorkspaces(ctx, u.ID)
	_, errs["ListMembers"] = st.ListMembers(ctx, ws.ID)
	errs["UpsertMember"] = st.UpsertMember(ctx, ws.ID, u.ID, domain.RoleEditor)
	errs["RemoveMember"] = st.RemoveMember(ctx, ws.ID, u.ID)
	_, errs["AllWorkspaces"] = st.AllWorkspaces(ctx)
	_, errs["ListAPIKeys"] = st.ListAPIKeys(ctx, u.ID)
	errs["DeleteAPIKey"] = st.DeleteAPIKey(ctx, u.ID, "k")
	errs["SignOutEverywhere"] = st.SignOutEverywhere(ctx, u.ID)
	_, errs["ListAudit"] = st.ListAudit(ctx, domain.AuditQuery{WorkspaceID: ws.ID})
	errs["SetSetting"] = st.SetSetting(ctx, "a", "b")
	_, errs["Setting"] = st.Setting(ctx, "a")
	_, errs["ListProviders"] = st.ListProviders(ctx, ws.ID)
	errs["UpdateProvider"] = st.UpdateProvider(ctx, domain.LLMProvider{ID: "p", WorkspaceID: ws.ID})
	errs["ClaimVolumes"] = st.ClaimVolumes(ctx, ws.ID, []string{"v"})
	_, errs["VolumeEntries"] = st.VolumeEntries(ctx, ws.ID)
	errs["SetProject"] = st.SetProject(ctx, "app", ws.ID, "x", "")
	_, _, errs["MigrationStatus"] = st.MigrationStatus(ctx)
	_, errs["CountInProject"] = st.CountInProject(ctx, ws.ID, "p")
	errs["PurgeExpiredSessions"] = st.PurgeExpiredSessions(ctx)
	errs["ForgetVolume"] = st.ForgetVolume(ctx, ws.ID, "v")
	for name, err := range errs {
		if err == nil {
			t.Errorf("%s on a closed database returned no error", name)
		}
	}
}

// A database of the schema before the reset is refused with a clear
// message instead of failing on tables that already exist.
func TestRefusesTheOldSchema(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	if _, err := st.db.ExecContext(ctx, "INSERT INTO bun_migrations (name, group_id, migrated_at) VALUES ('20261211000001', 1, CURRENT_TIMESTAMP)"); err != nil {
		t.Fatal(err)
	}
	_, err := st.Migrate(ctx)
	if err == nil || !strings.Contains(err.Error(), "empty data directory") {
		t.Fatalf("got %v", err)
	}
	st.Close()
	if _, err := st.Migrate(ctx); err == nil {
		t.Fatal("a closed database migrated")
	}
}
