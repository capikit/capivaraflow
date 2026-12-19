package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"capivaraflow/internal/domain"
)

func TestInfraResourcesSaveAndVersion(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)

	r, changed, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws1", Kind: "config", Name: "web",
		Spec: json.RawMessage(`{"data":{"A":"1"}}`), CreatedBy: "u1"})
	if err != nil || !changed || r.Version != 1 || r.ID == "" || r.CreatedAt.IsZero() {
		t.Fatalf("create: %+v %v %v", r, changed, err)
	}
	if r.Labels == nil || len(r.Labels) != 0 {
		t.Fatalf("nil labels should be stored as an empty map: %#v", r.Labels)
	}

	// The same resource again changes nothing.
	same, changed, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws1", Kind: "config", Name: "web",
		Spec: json.RawMessage(`{"data":{"A":"1"}}`), CreatedBy: "u2"})
	if err != nil || changed || same.Version != 1 || same.ID != r.ID || same.CreatedBy != "u1" {
		t.Fatalf("unchanged save: %+v %v %v", same, changed, err)
	}

	// Labels alone change the row but not the version.
	lab, changed, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws1", Kind: "config", Name: "web",
		Spec: json.RawMessage(`{"data":{"A":"1"}}`), Labels: map[string]string{"tier": "web"}})
	if err != nil || !changed || lab.Version != 1 || lab.Labels["tier"] != "web" {
		t.Fatalf("labels: %+v %v %v", lab, changed, err)
	}

	// A new spec bumps the version and keeps id, creator and creation time.
	up, changed, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws1", Kind: "config", Name: "web",
		Spec: json.RawMessage(`{"data":{"A":"2"}}`), Labels: map[string]string{"tier": "web"}, CreatedBy: "u3"})
	if err != nil || !changed || up.Version != 2 || up.ID != r.ID || up.CreatedBy != "u1" || !up.CreatedAt.Equal(r.CreatedAt) {
		t.Fatalf("update: %+v %v %v", up, changed, err)
	}

	// New data bumps it too.
	d, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws1", Kind: "config", Name: "web",
		Spec: json.RawMessage(`{"data":{"A":"2"}}`), Labels: map[string]string{"tier": "web"}, Data: []byte("sealed")})
	if err != nil || d.Version != 3 || string(d.Data) != "sealed" {
		t.Fatalf("data: %+v %v", d, err)
	}

	got, err := st.InfraResource(ctx, "ws1", "config", "web")
	if err != nil || got.Version != 3 || got.Labels["tier"] != "web" || string(got.Spec) != `{"data":{"A":"2"}}` {
		t.Fatalf("read: %+v %v", got, err)
	}
	if _, err := st.InfraResource(ctx, "ws2", "config", "web"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("another workspace's resource: %v", err)
	}
}

func TestInfraResourcesRefOwnerAndEmptySpec(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)

	// An empty spec is stored as {}.
	r, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws1", Kind: "volume", Name: "data", Ref: "ws-1_data"})
	if err != nil || string(r.Spec) != "{}" {
		t.Fatalf("empty spec: %s %v", r.Spec, err)
	}
	// Saving without a ref keeps the old one.
	r2, changed, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws1", Kind: "volume", Name: "data", Spec: json.RawMessage(`{}`)})
	if err != nil || changed || r2.Ref != "ws-1_data" {
		t.Fatalf("ref kept: %+v %v %v", r2, changed, err)
	}
	// Owner and managed fields are a change, not a new version.
	r3, changed, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws1", Kind: "volume", Name: "data",
		Owner: "deployment/api", ManagedWorkflow: "wf1", ManagedNode: "n1"})
	if err != nil || !changed || r3.Version != 1 || r3.Owner != "deployment/api" || r3.ManagedWorkflow != "wf1" || r3.ManagedNode != "n1" {
		t.Fatalf("owner: %+v %v %v", r3, changed, err)
	}

	byRef, err := st.InfraResourceByRef(ctx, "volume", "ws-1_data")
	if err != nil || byRef.Name != "data" || byRef.WorkspaceID != "ws1" {
		t.Fatalf("by ref: %+v %v", byRef, err)
	}
	if _, err := st.InfraResourceByRef(ctx, "secret", "ws-1_data"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("by ref of another kind: %v", err)
	}
}

func TestInfraResourcesListAndDelete(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	for _, r := range []InfraResource{
		{WorkspaceID: "ws1", Kind: "volume", Name: "b"},
		{WorkspaceID: "ws1", Kind: "volume", Name: "a"},
		{WorkspaceID: "ws1", Kind: "config", Name: "z"},
		{WorkspaceID: "ws2", Kind: "volume", Name: "c"},
	} {
		if _, _, err := st.SaveInfraResource(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	vols, err := st.InfraResources(ctx, "ws1", "volume")
	if err != nil || len(vols) != 2 || vols[0].Name != "a" || vols[1].Name != "b" {
		t.Fatalf("volumes: %+v %v", vols, err)
	}
	all, err := st.InfraResources(ctx, "ws1", "")
	if err != nil || len(all) != 3 || all[0].Kind != "config" {
		t.Fatalf("every kind: %+v %v", all, err)
	}
	if err := st.DeleteInfraResource(ctx, "ws1", "volume", "a"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteInfraResource(ctx, "ws1", "volume", "a"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	if err := st.DeleteInfraResource(ctx, "ws1", "volume", "c"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("delete another workspace's: %v", err)
	}
	if list, _ := st.InfraResources(ctx, "ws2", "volume"); len(list) != 1 {
		t.Fatalf("other workspace touched: %+v", list)
	}
}

func TestEnsureVolumes(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	ws := "0f8e7d6c-5b4a-3928-1716-151413121110"
	// One made before keeps its folder.
	if _, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: ws, Kind: "volume", Name: "old", Ref: "old"}); err != nil {
		t.Fatal(err)
	}
	got, err := st.EnsureVolumes(ctx, ws, []string{"data", "old", "data"})
	if err != nil {
		t.Fatal(err)
	}
	if got["data"] != domain.VolumeDisk(ws, "data") || got["old"] != "old" || len(got) != 2 {
		t.Fatalf("refs: %v", got)
	}
	r, err := st.InfraResource(ctx, ws, "volume", "data")
	if err != nil || r.Ref != domain.VolumeDisk(ws, "data") || r.Version != 1 {
		t.Fatalf("created row: %+v %v", r, err)
	}
	// Asking again creates nothing new.
	again, err := st.EnsureVolumes(ctx, ws, []string{"data"})
	if err != nil || again["data"] != got["data"] {
		t.Fatalf("again: %v %v", again, err)
	}
	if list, _ := st.InfraResources(ctx, ws, "volume"); len(list) != 2 {
		t.Fatalf("rows: %+v", list)
	}
	for _, bad := range []string{"Data", "-x", "a_b", "x-", "../etc", ""} {
		if _, err := st.EnsureVolumes(ctx, ws, []string{bad}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if list, _ := st.InfraResources(ctx, ws, "volume"); len(list) != 2 {
		t.Fatalf("a bad name made a row: %+v", list)
	}
}

func TestInfraResourcesClosedStore(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	st.Close()
	if _, err := st.InfraResources(ctx, "ws", ""); err == nil {
		t.Error("list on a closed store")
	}
	if _, err := st.InfraResource(ctx, "ws", "volume", "a"); err == nil || errors.Is(err, domain.ErrNotFound) {
		t.Errorf("read on a closed store: %v", err)
	}
	if _, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws", Kind: "volume", Name: "a"}); err == nil {
		t.Error("save on a closed store")
	}
	if err := st.DeleteInfraResource(ctx, "ws", "volume", "a"); err == nil || errors.Is(err, domain.ErrNotFound) {
		t.Errorf("delete on a closed store: %v", err)
	}
	if _, err := st.InfraResourceByRef(ctx, "volume", "a"); err == nil || errors.Is(err, domain.ErrNotFound) {
		t.Errorf("by ref on a closed store: %v", err)
	}
	if _, err := st.EnsureVolumes(ctx, "ws", []string{"a"}); err == nil {
		t.Error("ensure on a closed store")
	}
}

// A row written without a spec (by hand, or by an older server) reads as {}.
func TestInfraResourceEmptySpecRow(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	row := infraResourceRow{ID: "r1", WorkspaceID: "ws", Kind: "network", Name: "back", Labels: "{}", Version: 1,
		CreatedAt: now(), UpdatedAt: now()}
	if _, err := st.db.NewInsert().Model(&row).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := st.InfraResource(ctx, "ws", "network", "back")
	if err != nil || string(r.Spec) != "{}" {
		t.Fatalf("%s %v", r.Spec, err)
	}
}

// Errors of the database while saving: another writer made the same
// resource first (a conflict), or the insert or update fails.
func TestSaveInfraResourceWriteErrors(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	for _, q := range []string{
		`CREATE TRIGGER t_dup BEFORE INSERT ON infra_resources WHEN NEW.name = 'dup' BEGIN
			INSERT INTO infra_resources (id, workspace_id, project_id, kind, name, spec, ref, labels, version, owner,
				managed_workflow, managed_node, created_by, created_at, updated_at)
			VALUES ('x' || NEW.id, NEW.workspace_id, '', NEW.kind, NEW.name, '{}', '', '{}', 1, '', '', '', '', NEW.created_at, NEW.updated_at);
		END`,
		`CREATE TRIGGER t_ins BEFORE INSERT ON infra_resources WHEN NEW.name = 'boom' BEGIN SELECT RAISE(ABORT, 'insert refused'); END`,
		`CREATE TRIGGER t_upd BEFORE UPDATE ON infra_resources WHEN NEW.name = 'stuck' BEGIN SELECT RAISE(ABORT, 'update refused'); END`,
	} {
		if _, err := st.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws", Kind: "volume", Name: "dup"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("made meanwhile: %v", err)
	}
	if _, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws", Kind: "volume", Name: "boom"}); err == nil || errors.Is(err, domain.ErrConflict) {
		t.Fatalf("insert error: %v", err)
	}
	if _, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws", Kind: "volume", Name: "stuck"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SaveInfraResource(ctx, InfraResource{WorkspaceID: "ws", Kind: "volume", Name: "stuck", Spec: json.RawMessage(`{"sizeMb":1}`)}); err == nil {
		t.Fatal("update error hidden")
	}
}

// A volume a workflow step used before volumes were resources keeps its
// folder (named by the plain name); a new one gets its workspace's name.
func TestVolumesKeepTheirOldFolder(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	if err := st.ClaimVolumes(ctx, "ws", []string{"media"}); err != nil {
		t.Fatal(err)
	}
	refs, err := st.EnsureVolumes(ctx, "ws", []string{"media", "fresh"})
	if err != nil {
		t.Fatal(err)
	}
	if refs["media"] != "media" || refs["fresh"] != domain.VolumeDisk("ws", "fresh") {
		t.Fatalf("refs: %v", refs)
	}
	// Another workspace's old volume is not adopted.
	if ref, _ := st.VolumeRef(ctx, "other", "media"); ref != domain.VolumeDisk("other", "media") {
		t.Fatalf("other workspace: %s", ref)
	}
}
