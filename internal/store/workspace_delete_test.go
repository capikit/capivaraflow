package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"capivaraflow/internal/domain"
)

// notOfAWorkspace are the tables whose rows belong to no workspace.
var notOfAWorkspace = map[string]bool{"users": true, "sessions": true, "invites": true, "oauth_clients": true, "settings": true}

// fill puts a row of a workspace in every table that keeps something of one:
// each id is "<ws>-<table>", and each column that names a row of another table
// names the one of the same workspace.
func fill(t *testing.T, st *Store, ws string) {
	t.Helper()
	parents := map[string]string{"ProjectID": "projects", "WorkflowID": "workflows", "ExecutionID": "executions",
		"ConversationID": "conversations", "RoomID": "rooms", "AppID": "apps", "JobID": "jobs", "ServiceID": "services",
		"KeyID": "api_keys", "ClientID": "oauth_clients", "UserID": "users"}
	for _, m := range rowModels {
		typ := reflect.TypeOf(m).Elem()
		table := st.db.Table(typ).Name
		if notOfAWorkspace[table] {
			continue
		}
		row := reflect.New(typ)
		for i := range typ.NumField() {
			f, v := typ.Field(i), row.Elem().Field(i)
			switch {
			case f.Name == "BaseModel":
			case f.Name == "WorkspaceID":
				v.SetString(ws)
			case f.Name == "ID":
				v.SetString(ws + "-" + table)
				if table == "workspaces" {
					v.SetString(ws)
				}
			case v.Kind() == reflect.String && parents[f.Name] != "":
				v.SetString(ws + "-" + parents[f.Name])
			case v.Kind() == reflect.String:
				// Its own in each workspace, and short: some columns take 16 letters.
				v.SetString(ws[:1] + ws[len(ws)-8:] + "-" + strings.ToLower(f.Name[:min(len(f.Name), 6)]))
			case v.Type() == reflect.TypeOf(time.Time{}):
				v.Set(reflect.ValueOf(now()))
			case v.Type() == reflect.TypeOf(json.RawMessage{}):
				v.SetBytes([]byte(`"` + ws + `"`))
			case v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8:
				v.SetBytes([]byte(strconv.Quote(ws))) // JSON, which some of them must be
			}
		}
		if _, err := st.db.NewInsert().Model(row.Interface()).Exec(context.Background()); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
	}
}

// left lists the tables that still have a row of the workspace, wherever its
// id shows.
func left(t *testing.T, st *Store, ws string) []string {
	t.Helper()
	var out []string
	for _, m := range rowModels {
		typ := reflect.TypeOf(m).Elem()
		rows := reflect.New(reflect.SliceOf(typ))
		if err := st.db.NewSelect().Model(rows.Interface()).Scan(context.Background()); err != nil {
			t.Fatal(err)
		}
		for i := range rows.Elem().Len() {
			if strings.Contains(fmt.Sprintf("%+v", rows.Elem().Index(i).Interface()), ws) {
				out = append(out, st.db.Table(typ).Name)
				break
			}
		}
	}
	return out
}

// Deleting a workspace takes everything it has out of the database and leaves
// the others as they were. A new table fails here until deleteWorkspaceRows
// knows it.
func TestDeleteWorkspace(t *testing.T) {
	checkDeleteWorkspace(t, newStore(t), "gone0000", "stays000")
}

// The same on the other databases (see TestMigrationLockElsewhere).
func TestDeleteWorkspaceElsewhere(t *testing.T) {
	driver, dsn := os.Getenv("CAPIVARAFLOW_TEST_DB_DRIVER"), os.Getenv("CAPIVARAFLOW_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("no database named in CAPIVARAFLOW_TEST_DB_DSN")
	}
	st, err := Open(driver, dsn)
	must(t, err)
	defer st.Close()
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(time.Now().UnixNano(), 36)
	checkDeleteWorkspace(t, st, "gone"+id, "stays"+id)
}

func checkDeleteWorkspace(t *testing.T, st *Store, gone, stays string) {
	ctx := context.Background()
	fill(t, st, gone)
	fill(t, st, stays)
	before := left(t, st, stays)
	if want := len(rowModels) - len(notOfAWorkspace); len(before) != want || len(left(t, st, gone)) != want {
		t.Fatalf("filled %d of %d tables", len(before), want)
	}

	// While it has infrastructure, or something runs in it, nothing is touched.
	err := st.DeleteWorkspace(ctx, gone)
	var inUse *domain.WorkspaceInUse
	if !errors.As(err, &inUse) || !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a workspace with containers was deleted: %v", err)
	}
	if n := inUse.Contents.Infra["container"]; n != 1 {
		t.Fatalf("containers: %d of %v", n, inUse.Contents.Infra)
	}
	if got := left(t, st, gone); len(got) != len(before) {
		t.Fatalf("a refused deletion took rows with it: %v", got)
	}

	for _, m := range []any{(*serviceRow)(nil), (*jobRow)(nil), (*volumeRow)(nil), (*imageBuildRow)(nil), (*infraResourceRow)(nil)} {
		if _, err := st.db.NewDelete().Model(m).Where("workspace_id = ?", gone).Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}
	must(t, st.SetExecutionStatus(ctx, gone+"-executions", domain.StatusWaiting))
	if err = st.DeleteWorkspace(ctx, gone); err == nil || !strings.Contains(err.Error(), "1 execution") {
		t.Fatalf("a workspace with a run waiting was deleted: %v", err)
	}
	must(t, st.SetExecutionStatus(ctx, gone+"-executions", domain.StatusSuccess))
	must(t, st.EndAgentTurn(ctx, gone+"-agent_turns", domain.TurnRunning, "", ""))
	if err = st.DeleteWorkspace(ctx, gone); err == nil || !strings.Contains(err.Error(), "assistant") {
		t.Fatalf("a workspace where the assistant is answering was deleted: %v", err)
	}
	must(t, st.EndAgentTurn(ctx, gone+"-agent_turns", domain.TurnDone, "", ""))

	must(t, st.DeleteWorkspace(ctx, gone))
	if got := left(t, st, gone); len(got) != 0 {
		t.Fatalf("still has rows in %v", got)
	}
	if got := left(t, st, stays); !reflect.DeepEqual(got, before) {
		t.Fatalf("the other workspace lost rows: %v, had %v", got, before)
	}
	if err := st.DeleteWorkspace(ctx, gone); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleting it twice: %v", err)
	}

	// What a schedule that fired meanwhile left behind.
	must(t, st.CreateExecution(ctx, &domain.Execution{WorkspaceID: gone, WorkflowID: "w", Status: domain.StatusError}))
	must(t, st.ForgetWorkspace(ctx, gone))
	if got := left(t, st, gone); len(got) != 0 {
		t.Fatalf("still has rows in %v", got)
	}
}

// A workspace changes name, and changes owner only to an admin of it whose
// account works.
func TestRenameAndPassOn(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	ana, ws := seed(t, st)
	must(t, st.RenameWorkspace(ctx, ws.ID, "Harbor Coffee"))
	if got, _ := st.UserWorkspaces(ctx, ana.ID); len(got) != 1 || got[0].Name != "Harbor Coffee" {
		t.Fatalf("renamed: %+v", got)
	}
	bruno := &domain.User{Email: "bruno@example.com", Name: "Bruno Reis", PasswordHash: "x"}
	must(t, st.CreateUser(ctx, bruno))
	if err := st.PassWorkspaceOn(ctx, ws.ID, bruno.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("passed on to somebody who is not a member: %v", err)
	}
	must(t, st.UpsertMember(ctx, ws.ID, bruno.ID, domain.RoleEditor))
	if err := st.PassWorkspaceOn(ctx, ws.ID, bruno.ID); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("passed on to an editor: %v", err)
	}
	must(t, st.UpsertMember(ctx, ws.ID, bruno.ID, domain.RoleAdmin))
	at := time.Now()
	off := *bruno
	off.DisabledAt = &at
	must(t, st.UpdateAccount(ctx, off))
	if err := st.PassWorkspaceOn(ctx, ws.ID, bruno.ID); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("passed on to a disabled account: %v", err)
	}
	must(t, st.UpdateAccount(ctx, *bruno))
	must(t, st.PassWorkspaceOn(ctx, ws.ID, bruno.ID))
	for who, want := range map[string]domain.Role{ana.ID: domain.RoleAdmin, bruno.ID: domain.RoleOwner} {
		if got, err := st.MemberRole(ctx, ws.ID, who); err != nil || got != want {
			t.Fatalf("%s is %s, want %s (%v)", who, got, want, err)
		}
	}
	// The former owner can leave now.
	must(t, st.RemoveMember(ctx, ws.ID, ana.ID))
}
