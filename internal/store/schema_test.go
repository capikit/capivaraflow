package store

import (
	"context"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

// rowModels is every table's row type. A new table adds its row here.
var rowModels = []any{
	(*pausedStepRow)(nil),
	(*credentialRefRow)(nil),
	(*infraResourceRow)(nil),
	(*routeAccessRow)(nil),
	(*agentTurnRow)(nil),
	(*appLinkRow)(nil),
	(*mediaRow)(nil),
	(*dataKeyRow)(nil),
	(*infraEventRow)(nil),
	(*serviceRow)(nil),
	(*triggerStateRow)(nil),
	(*oauthClientRow)(nil),
	(*oauthGrantRow)(nil),
	(*jobRow)(nil),
	(*jobRunRow)(nil),
	(*volumeRow)(nil),
	(*projectRow)(nil),
	(*folderRow)(nil),
	(*appRow)(nil),
	(*appVersionRow)(nil),
	(*imageBuildRow)(nil),
	(*inviteRow)(nil),
	(*triggerEventRow)(nil),
	(*userRow)(nil),
	(*sessionRow)(nil),
	(*apiKeyRow)(nil),
	(*workspaceRow)(nil),
	(*memberRow)(nil),
	(*workflowRow)(nil),
	(*versionRow)(nil),
	(*executionRow)(nil),
	(*nodeRunRow)(nil),
	(*credentialRow)(nil),
	(*providerRow)(nil),
	(*conversationRow)(nil),
	(*messageRow)(nil),
	(*auditRow)(nil),
	(*settingRow)(nil),
	(*quotaRow)(nil),
	(*roomRow)(nil),
	(*roomParticipantRow)(nil),
	(*roomMessageRow)(nil),
	(*roomTaskRow)(nil),
	(*serviceRevisionRow)(nil)}

// The database the migrations make and the row types the code reads and
// writes describe the same tables and columns: a field added to a row without
// a migration (or a migration without the field) fails here, not on a server.
func TestMigrationsMatchRowTypes(t *testing.T) {
	ctx := context.Background()
	st, err := Open("sqlite", "file:"+filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var dbTables []string
	if err := st.db.NewRaw("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'bun_%' AND name NOT LIKE 'sqlite_%'").Scan(ctx, &dbTables); err != nil {
		t.Fatal(err)
	}
	inDB := map[string]bool{}
	for _, n := range dbTables {
		inDB[n] = true
	}
	for _, m := range rowModels {
		tb := st.db.Table(reflect.TypeOf(m))
		name := tb.Name
		if !inDB[name] {
			t.Errorf("%T: table %s is made by no migration", m, name)
			continue
		}
		delete(inDB, name)
		var cols []string
		if err := st.db.NewRaw("SELECT name FROM pragma_table_info(?)", name).Scan(ctx, &cols); err != nil {
			t.Fatal(err)
		}
		have := map[string]bool{}
		for _, c := range cols {
			have[c] = true
		}
		for _, f := range tb.Fields {
			if !have[f.Name] {
				t.Errorf("%s.%s (%T) is in the row type but no migration adds the column", name, f.Name, m)
			}
			delete(have, f.Name)
		}
		for c := range have {
			t.Errorf("%s.%s is in the database but not in %T", name, c, m)
		}
	}
	// Kept from before domains, and read once to make them (see migrations).
	delete(inDB, "routes")
	var left []string
	for n := range inDB {
		left = append(left, n)
	}
	sort.Strings(left)
	if len(left) > 0 {
		t.Errorf("tables with no row type in rowModels: %v", left)
	}
}
