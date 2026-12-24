package infra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/orchestrator"
	"capivaraflow/internal/store"
)

// storeEngine reports volume sizes, removes volumes and knows subnets.
type storeEngine struct {
	container.Engine
	vols      []container.VolumeInfo
	volsErr   error
	removeErr error
	removed   []string
}

func (e *storeEngine) Volumes(context.Context) ([]container.VolumeInfo, error) {
	return e.vols, e.volsErr
}

func (e *storeEngine) RemoveVolume(_ context.Context, name string) error {
	e.removed = append(e.removed, name)
	return e.removeErr
}

func (e *storeEngine) NetworkSubnet(name string) string {
	if strings.Contains(name, "back") {
		return "10.89.7.0/24"
	}
	return ""
}

func statusDetails(o resource.Object) map[string]any {
	d, _ := o.Status.Details.(map[string]any)
	return d
}

func TestSecretValuesStayHidden(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	s := objOf("secret", "db", map[string]any{"data": map[string]any{"PASSWORD": "hunter2", "USER": "app"}})
	if _, err := m.Create(ctx, "ws", s, Opts{}); err != nil {
		t.Fatal(err)
	}
	got, err := m.Get(ctx, "ws", "secret", "db")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Spec) != 0 || got.Meta.Version != 1 || got.Status.Summary != "2 keys" || got.Status.State != resource.StateIdle {
		t.Fatalf("secret shown: %+v %+v %+v", got.Spec, got.Meta, got.Status)
	}
	if keys := statusDetails(got)["keys"]; fmt.Sprint(keys) != "[PASSWORD USER]" {
		t.Fatalf("keys: %v", keys)
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "hunter2") {
		t.Fatalf("the value shows: %s", b)
	}
	r, _ := st.InfraResource(ctx, "ws", "secret", "db")
	if strings.Contains(string(r.Data), "hunter2") || strings.Contains(string(r.Spec), "hunter2") {
		t.Fatal("the value is stored in the clear")
	}
	list, err := m.List(ctx, "ws", "secret", "")
	if err != nil || len(list) != 1 || len(list[0].Spec) != 0 {
		t.Fatalf("list: %+v %v", list, err)
	}

	src, err := m.Source(ctx, "ws", "secret", "db")
	if err != nil || src.Data["PASSWORD"] != "hunter2" || src.Version != 1 {
		t.Fatalf("source: %+v %v", src, err)
	}

	// The same values change nothing; a change is reported without values.
	out, err := m.Edit(ctx, "ws", "secret", "db", resource.Object{Spec: map[string]any{"data": map[string]any{"PASSWORD": "hunter2"}}}, Opts{})
	mustOutcome(t, out, err, ActUnchanged)
	out, err = m.Edit(ctx, "ws", "secret", "db", resource.Object{Spec: map[string]any{"data": map[string]any{"PASSWORD": "s3cret"}}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if len(out.Changes) != 1 || out.Changes[0].Field != "data.PASSWORD" || out.Changes[0].Before != "(hidden)" || out.Changes[0].After != "(hidden)" {
		t.Fatalf("changes: %+v", out.Changes)
	}
	b, _ = json.Marshal(out)
	if strings.Contains(string(b), "s3cret") || strings.Contains(string(b), "hunter2") {
		t.Fatalf("outcome shows a value: %s", b)
	}
	src, _ = m.Source(ctx, "ws", "secret", "db")
	if src.Data["PASSWORD"] != "s3cret" || src.Data["USER"] != "app" || src.Version != 2 {
		t.Fatalf("after edit: %+v", src)
	}
	if got, _ := m.Get(ctx, "ws", "secret", "db"); got.Meta.Version != 2 {
		t.Fatalf("version: %d", got.Meta.Version)
	}

	// Apply merges the file's keys in.
	outs, err := m.Apply(ctx, "ws", []resource.Object{objOf("secret", "db", map[string]any{"data": map[string]any{"TOKEN": "t"}})}, Opts{})
	if err != nil || outs[0].Action != ActUpdated {
		t.Fatalf("apply: %+v %v", outs, err)
	}
	src, _ = m.Source(ctx, "ws", "secret", "db")
	if len(src.Data) != 3 || src.Data["TOKEN"] != "t" {
		t.Fatalf("after apply: %+v", src.Data)
	}

	// A dry run changes nothing.
	if _, err := m.Edit(ctx, "ws", "secret", "db", resource.Object{Spec: map[string]any{"data": map[string]any{"TOKEN": "u"}}}, Opts{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if src, _ := m.Source(ctx, "ws", "secret", "db"); src.Data["TOKEN"] != "t" || src.Version != 3 {
		t.Fatalf("dry run changed it: %+v", src)
	}

	// Labels of a secret are kept in its row.
	if _, err := m.Edit(ctx, "ws", "secret", "db", resource.Object{Labels: map[string]string{"team": "a"}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Get(ctx, "ws", "secret", "db"); got.Labels["team"] != "a" {
		t.Fatalf("labels: %v", got.Labels)
	}
	if src, _ := m.Source(ctx, "ws", "secret", "db"); len(src.Data) != 3 {
		t.Fatalf("a label change lost values: %+v", src.Data)
	}
}

// Edit's contract: a key set to null is removed (fullData's comment says
// so too).
func TestSecretEditNullRemovesKey(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "ws", objOf("secret", "db", map[string]any{"data": map[string]any{"A": "1", "B": "2"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	// fullData itself removes a null key and clears on data: null.
	data, err := secretKind{m}.fullData(ctx, "ws", objOf("secret", "db", map[string]any{"data": map[string]any{"A": nil, "C": 3}}))
	if err != nil || data["C"] != "3" || data["B"] != "2" {
		t.Fatalf("fullData: %v %v", data, err)
	}
	if _, ok := data["A"]; ok {
		t.Fatalf("fullData kept A: %v", data)
	}
	data, err = secretKind{m}.fullData(ctx, "ws", objOf("secret", "db", map[string]any{"data": nil}))
	if err != nil || len(data) != 0 {
		t.Fatalf("fullData with data: null: %v %v", data, err)
	}
	if _, err := (secretKind{m}).fullData(ctx, "ws", objOf("secret", "db", map[string]any{"data": "x"})); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("fullData of a string: %v", err)
	}
	out, err := m.Edit(ctx, "ws", "secret", "db", resource.Object{Spec: map[string]any{"data": map[string]any{"A": nil}}}, Opts{})
	if err != nil {
		t.Fatal(err)
	}
	src, _ := m.Source(ctx, "ws", "secret", "db")
	if _, ok := src.Data["A"]; ok || out.Action != ActUpdated {
		t.Fatalf("data.A: null kept the key: action %s, keys %v", out.Action, keysOf(src.Data))
	}
	// data: null empties it.
	if out, err = m.Edit(ctx, "ws", "secret", "db", resource.Object{Spec: map[string]any{"data": nil}}, Opts{}); err != nil {
		t.Fatal(err)
	}
	if src, _ := m.Source(ctx, "ws", "secret", "db"); len(src.Data) != 0 || out.Action != ActUpdated {
		t.Fatalf("data: null: action %s, keys %v", out.Action, keysOf(src.Data))
	}
}

func TestSecretChecks(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	many := map[string]any{}
	for i := range maxSourceKeys + 1 {
		many[fmt.Sprintf("K%d", i)] = "v"
	}
	for name, data := range map[string]map[string]any{
		"too many keys": many,
		"bad key":       {"A B": "v"},
		"slash key":     {"a/b": "v"},
		"too big":       {"BIG": strings.Repeat("x", maxSourceBytes+1)},
	} {
		if _, err := m.Create(ctx, "ws", objOf("secret", "s", map[string]any{"data": data}), Opts{}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("secret %s: %v", name, err)
		}
		if _, err := m.Create(ctx, "ws", objOf("config", "c", map[string]any{"data": data}), Opts{}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("config %s: %v", name, err)
		}
	}
	if err := sourceData(map[string]string{"": "v"}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("empty key: %v", err)
	}
	if err := sourceData(map[string]string{strings.Repeat("k", 254): "v"}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("long key: %v", err)
	}

	// Without a vault, secrets are refused (a dry run still checks).
	vault := m.Vault
	m.Vault = nil
	if _, err := m.Create(ctx, "ws", objOf("secret", "s", map[string]any{"data": map[string]any{"A": "1"}}), Opts{DryRun: true}); err != nil {
		t.Fatalf("dry run without a vault: %v", err)
	}
	if _, err := m.Create(ctx, "ws", objOf("secret", "s", map[string]any{"data": map[string]any{"A": "1"}}), Opts{}); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("no vault: %v", err)
	}
	m.Vault = vault
	if _, err := m.Create(ctx, "ws", objOf("secret", "s", map[string]any{"data": map[string]any{"A": "1"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	m.Vault = nil
	if _, err := m.Source(ctx, "ws", "secret", "s"); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("source without a vault: %v", err)
	}
	if _, err := m.Edit(ctx, "ws", "secret", "s", resource.Object{Spec: map[string]any{"data": map[string]any{"A": "2"}}}, Opts{}); err == nil {
		t.Fatal("edit without a vault")
	}
	m.Vault = vault

	// A secret whose sealed values do not open cannot be read or changed.
	r, _ := st.InfraResource(ctx, "ws", "secret", "s")
	r.Data = []byte("garbage")
	if _, _, err := st.SaveInfraResource(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Source(ctx, "ws", "secret", "s"); err == nil || !strings.Contains(err.Error(), `secret "s" cannot be read`) {
		t.Fatalf("source of a broken secret: %v", err)
	}
	if _, err := m.Edit(ctx, "ws", "secret", "s", resource.Object{Spec: map[string]any{"data": map[string]any{"A": "2"}}}, Opts{}); err == nil {
		t.Fatal("edit of a broken secret")
	}
	if _, err := m.Apply(ctx, "ws", []resource.Object{objOf("secret", "s", nil)}, Opts{}); err == nil {
		t.Fatal("apply of a broken secret")
	}
	// It still shows by its keys.
	if got, err := m.Get(ctx, "ws", "secret", "s"); err != nil || statusDetails(got)["keys"] == nil {
		t.Fatalf("get of a broken secret: %+v %v", got, err)
	}

	// A secret with no values reads as empty.
	if _, _, err := st.SaveInfraResource(ctx, store.InfraResource{WorkspaceID: "ws", Kind: "secret", Name: "empty"}); err != nil {
		t.Fatal(err)
	}
	if src, err := m.Source(ctx, "ws", "secret", "empty"); err != nil || len(src.Data) != 0 {
		t.Fatalf("empty secret: %+v %v", src, err)
	}
	if got, _ := m.Get(ctx, "ws", "secret", "empty"); got.Status.Summary != "0 keys" {
		t.Fatalf("empty secret status: %+v", got.Status)
	}
}

func TestSourceKinds(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "ws", objOf("config", "web", map[string]any{"data": map[string]any{"MODE": "prod"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	src, err := m.Source(ctx, "ws", "config", "web")
	if err != nil || src.Data["MODE"] != "prod" || src.Version != 1 {
		t.Fatalf("config source: %+v %v", src, err)
	}
	if _, err := m.Source(ctx, "ws", "config", "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := m.Create(ctx, "ws", objOf("volume", "data", nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Source(ctx, "ws", "volume", "data"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a volume is no source: %v", err)
	}
	got, _ := m.Get(ctx, "ws", "config", "web")
	if got.Status.Summary != "1 key" || got.Meta.Version != 1 {
		t.Fatalf("config status: %+v", got.Status)
	}
}

func TestSecretsAndConfigsInUse(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "ws", objOf("secret", "db", map[string]any{"data": map[string]any{"PASSWORD": "x"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "ws", objOf("config", "web", map[string]any{"data": map[string]any{"MODE": "prod"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveJob(ctx, domain.Job{WorkspaceID: "ws", Name: "reader", Image: "alpine:3",
		SecretEnv: map[string]domain.SecretRef{"P": {Secret: "db", Key: "PASSWORD"}, "M": {Config: "web", Key: "MODE"}}}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"secret", "config"} {
		name := map[string]string{"secret": "db", "config": "web"}[kind]
		got, _ := m.Get(ctx, "ws", kind, name)
		if got.Status.State != resource.StateReady || fmt.Sprint(statusDetails(got)["usedBy"]) != "[job/reader]" {
			t.Errorf("%s status: %+v", kind, got.Status)
		}
		_, err := m.Delete(ctx, "ws", kind, name, Opts{})
		if !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "job/reader") {
			t.Errorf("%s delete in use: %v", kind, err)
		}
	}
	// Once nothing reads them they go.
	j, _ := st.Job(ctx, "ws", "reader")
	if err := st.DeleteJob(ctx, "ws", j.ID); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"secret", "config"} {
		name := map[string]string{"secret": "db", "config": "web"}[kind]
		if _, err := m.Delete(ctx, "ws", kind, name, Opts{}); err != nil {
			t.Errorf("%s delete: %v", kind, err)
		}
	}
}

func TestVolumes(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, "ws", objOf("volume", "data", map[string]any{"sizeMb": -1}), Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("negative size: %v", err)
	}
	if _, err := m.Create(ctx, "ws", objOf("volume", "data", map[string]any{"sizeMb": 10}), Opts{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InfraResource(ctx, "ws", "volume", "data"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a dry run made the volume: %v", err)
	}
	if _, err := m.Create(ctx, "ws", objOf("volume", "data", map[string]any{"sizeMb": 10}), Opts{UserID: "u1"}); err != nil {
		t.Fatal(err)
	}
	r, _ := st.InfraResource(ctx, "ws", "volume", "data")
	if r.Ref != domain.VolumeDisk("ws", "data") || r.CreatedBy != "u1" {
		t.Fatalf("row: %+v", r)
	}

	// Without an engine that tells sizes the volume is "empty".
	got, _ := m.Get(ctx, "ws", "volume", "data")
	if got.Status.State != resource.StateIdle || got.Status.Summary != "empty" || fmt.Sprint(statusDetails(got)["usedBy"]) != "[]" {
		t.Fatalf("status: %+v", got.Status)
	}

	eng := &storeEngine{vols: []container.VolumeInfo{{Name: r.Ref, SizeMB: 1.5}}}
	m.Engine = eng
	got, _ = m.Get(ctx, "ws", "volume", "data")
	if got.Status.Summary != "1.5 MB of 10 MB" || got.Status.State != resource.StateIdle || statusDetails(got)["sizeMb"] != 1.5 {
		t.Fatalf("sized: %+v", got.Status)
	}
	eng.vols[0].SizeMB = 12
	if list, _ := m.List(ctx, "ws", "volume", ""); list[0].Status.State != resource.StateFailed || list[0].Status.Reason != "Full" {
		t.Fatalf("full: %+v", list[0].Status)
	}
	eng.vols[0].SizeMB = -1 // the engine cannot tell
	if got, _ := m.Get(ctx, "ws", "volume", "data"); got.Status.Summary != "empty" {
		t.Fatalf("unknown size: %+v", got.Status)
	}
	eng.volsErr = errors.New("boom")
	if got, err := m.Get(ctx, "ws", "volume", "data"); err != nil || got.Status.Summary != "empty" {
		t.Fatalf("engine error: %+v %v", got.Status, err)
	}
	if _, err := m.List(ctx, "ws", "volume", ""); err != nil {
		t.Fatal(err)
	}
	eng.volsErr = nil

	// Editing keeps the folder.
	out, err := m.Edit(ctx, "ws", "volume", "data", resource.Object{Spec: map[string]any{"sizeMb": 20}}, Opts{})
	mustOutcome(t, out, err, ActUpdated)
	if r2, _ := st.InfraResource(ctx, "ws", "volume", "data"); r2.Ref != r.Ref {
		t.Fatalf("ref changed: %q", r2.Ref)
	}

	// A volume is in use while a job mounts it.
	if _, err := m.Create(ctx, "ws", objOf("job", "backup", map[string]any{"image": "alpine:3", "volumes": []any{"data:/data"}}), Opts{}); err != nil {
		t.Fatal(err)
	}
	got, _ = m.Get(ctx, "ws", "volume", "data")
	if got.Status.State != resource.StateReady || fmt.Sprint(statusDetails(got)["usedBy"]) != "[job/backup]" {
		t.Fatalf("in use: %+v", got.Status)
	}
	if _, err := m.Delete(ctx, "ws", "volume", "data", Opts{}); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), "job/backup") {
		t.Fatalf("delete in use: %v", err)
	}
	if _, err := m.Delete(ctx, "ws", "job", "backup", Opts{}); err != nil {
		t.Fatal(err)
	}

	// The engine's answers when removing.
	eng.removeErr = container.ErrVolumeInUse
	if _, err := m.Delete(ctx, "ws", "volume", "data", Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("engine in use: %v", err)
	}
	eng.removeErr = errors.New("disk on fire")
	if _, err := m.Delete(ctx, "ws", "volume", "data", Opts{}); err == nil || !strings.Contains(err.Error(), "disk on fire") {
		t.Fatalf("engine error: %v", err)
	}
	eng.removeErr = container.ErrNotFound
	if _, err := m.Delete(ctx, "ws", "volume", "data", Opts{}); err != nil {
		t.Fatalf("engine has no such volume: %v", err)
	}
	if !slices.Contains(eng.removed, r.Ref) {
		t.Fatalf("removed: %v", eng.removed)
	}
	if _, err := st.InfraResource(ctx, "ws", "volume", "data"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("row left: %v", err)
	}
}

func TestVolumeFolderTaken(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	// A volume made before under another name already has the folder.
	if _, _, err := st.SaveInfraResource(ctx, store.InfraResource{WorkspaceID: "ws", Kind: "volume", Name: "old", Ref: domain.VolumeDisk("ws", "data")}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(ctx, "ws", objOf("volume", "data", nil), Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("folder taken: %v", err)
	}
	// A volume removed behind the manager's back is not found.
	if err := m.Supply().VolumeOps().Remove(ctx, "ws", objOf("volume", "gone", nil), Opts{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("remove missing: %v", err)
	}
}

func TestVolumeFileActions(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	m.Engine = volumeEngine{dir: filepath.Join(t.TempDir(), "volumes")}
	if _, err := m.Create(ctx, "ws", objOf("volume", "assets", nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	act := func(action string, args map[string]any, opt Opts) (any, error) {
		return m.Act(ctx, "ws", "volume", "assets", action, args, opt)
	}
	if res, err := act("write", map[string]any{"path": "a/b.txt", "content": "hello"}, Opts{DryRun: true}); err != nil || !strings.Contains(fmt.Sprint(res), "would write a/b.txt") {
		t.Fatalf("dry write: %v %v", res, err)
	}
	if _, err := act("read", map[string]any{"path": "a/b.txt"}, Opts{}); err == nil {
		t.Fatal("a dry run wrote the file")
	}
	res, err := act("write", map[string]any{"path": "a/b.txt", "content": "hello"}, Opts{})
	if err != nil || res.(map[string]any)["size"] != int64(5) {
		t.Fatalf("write: %v %v", res, err)
	}
	res, err = act("read", map[string]any{"path": "a/b.txt"}, Opts{})
	if r := res.(map[string]any); err != nil || r["content"] != "hello" || r["truncated"] != false || r["size"] != int64(5) {
		t.Fatalf("read: %v %v", res, err)
	}
	// A file that is not text goes and comes as base64.
	if _, err := act("write", map[string]any{"path": "a/bin", "content": "AP8B", "encoding": "base64"}, Opts{}); err != nil {
		t.Fatalf("write base64: %v", err)
	}
	res, err = act("read", map[string]any{"path": "a/bin"}, Opts{})
	if r := res.(map[string]any); err != nil || r["content"] != "AP8B" || r["encoding"] != "base64" {
		t.Fatalf("read binary: %v %v", res, err)
	}
	res, err = act("read", map[string]any{"path": "a/b.txt", "encoding": "base64"}, Opts{})
	if r := res.(map[string]any); err != nil || r["content"] != "aGVsbG8=" {
		t.Fatalf("read as base64: %v %v", res, err)
	}
	for _, args := range []map[string]any{
		{"path": "a/x", "content": "!!", "encoding": "base64"},
		{"path": "a/x", "content": "x", "encoding": "hex"},
	} {
		if _, err := act("write", args, Opts{}); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("write %v: %v", args, err)
		}
	}
	if _, err := act("read", map[string]any{"path": "a/b.txt", "encoding": "hex"}, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("read hex: %v", err)
	}
	res, err = act("files", map[string]any{"path": "a"}, Opts{})
	if err != nil || !strings.Contains(fmt.Sprint(res), "b.txt") {
		t.Fatalf("files: %v %v", res, err)
	}
	if res, err := act("remove", map[string]any{"path": "a", "recursive": true}, Opts{DryRun: true}); err != nil || !strings.Contains(fmt.Sprint(res), "would remove a") {
		t.Fatalf("dry remove: %v %v", res, err)
	}
	if _, err := act("remove", map[string]any{"path": "a"}, Opts{}); err == nil {
		t.Fatal("removed a folder that is not empty without recursive")
	}
	if res, err := act("remove", map[string]any{"path": "a", "recursive": "true"}, Opts{}); err != nil || !strings.Contains(fmt.Sprint(res), "removed a") {
		t.Fatalf("remove: %v %v", res, err)
	}
	if _, err := act("read", map[string]any{"path": "a/b.txt"}, Opts{}); err == nil {
		t.Fatal("file left")
	}
	// A big file is cut.
	big := strings.Repeat("x", 300<<10)
	if _, err := act("write", map[string]any{"path": "big", "content": big}, Opts{}); err != nil {
		t.Fatal(err)
	}
	res, _ = act("read", map[string]any{"path": "big"}, Opts{})
	if r := res.(map[string]any); r["truncated"] != true || len(r["content"].(string)) != 256<<10 {
		t.Fatalf("big read: truncated=%v len=%d", r["truncated"], len(r["content"].(string)))
	}
	if _, err := act("write", map[string]any{"path": "../x", "content": "x"}, Opts{}); err == nil {
		t.Fatal("wrote outside")
	}
	if _, err := m.Supply().VolumeOps().(desk.Actor).Act(ctx, "ws", &resource.Object{Name: "assets"}, "explode", nil, Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown action: %v", err)
	}
}

func TestNetworks(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	m.Engine = &storeEngine{}
	list, err := m.List(ctx, "ws", "network", "")
	if err != nil || len(list) != 1 || list[0].Name != "default" || list[0].Status.State != resource.StateIdle {
		t.Fatalf("default network: %+v %v", list, err)
	}
	if _, err := m.Create(ctx, "ws", objOf("network", "default", nil), Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("network default: %v", err)
	}
	for _, name := range []string{"none", "host", "private", "isolated", strings.Repeat("n", 40)} {
		if _, err := m.Create(ctx, "ws", objOf("network", name, nil), Opts{}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("network %s: %v", name, err)
		}
	}
	if _, err := m.Create(ctx, "ws", objOf("network", "back", nil), Opts{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	bad := objOf("network", "back", nil)
	bad.Project = "nope"
	if _, err := m.Create(ctx, "ws", bad, Opts{DryRun: true}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("dry run, unknown project: %v", err)
	}
	if _, err := m.Create(ctx, "ws", objOf("network", "back", nil), Opts{}); err != nil {
		t.Fatal(err)
	}
	r, _ := st.InfraResource(ctx, "ws", "network", "back")
	if r.Ref != container.NetworkFor("back", "ws") {
		t.Fatalf("ref: %q", r.Ref)
	}
	got, _ := m.Get(ctx, "ws", "network", "back")
	if got.Status.Summary != "10.89.7.0/24, 0 using it" || statusDetails(got)["subnet"] != "10.89.7.0/24" {
		t.Fatalf("status: %+v", got.Status)
	}
	if _, err := m.Get(ctx, "ws", "network", "front"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if got, err := m.Get(ctx, "ws", "network", "default"); err != nil || got.Name != "default" {
		t.Fatalf("get default: %+v %v", got, err)
	}

	// The default network is never deleted.
	if _, err := m.Delete(ctx, "ws", "network", "default", Opts{}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("delete default: %v", err)
	}

	// In use while a job is on it.
	if _, err := m.Create(ctx, "ws", objOf("job", "probe", map[string]any{"image": "alpine:3", "network": "back"}), Opts{}); err != nil {
		t.Fatal(err)
	}
	got, _ = m.Get(ctx, "ws", "network", "back")
	if got.Status.State != resource.StateReady || fmt.Sprint(statusDetails(got)["usedBy"]) != "[job/probe]" {
		t.Fatalf("in use: %+v", got.Status)
	}
	if _, err := m.Delete(ctx, "ws", "network", "back", Opts{}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("delete in use: %v", err)
	}
	if _, err := m.Delete(ctx, "ws", "job", "probe", Opts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Delete(ctx, "ws", "network", "back", Opts{}); err != nil {
		t.Fatal(err)
	}
	if list, _ := m.List(ctx, "ws", "network", ""); len(list) != 1 {
		t.Fatalf("after delete: %+v", list)
	}
}

func TestStoreKindsClosedStore(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	st.Close()
	for _, kind := range []string{"volume", "secret", "config", "network"} {
		if _, err := m.List(ctx, "ws", kind, ""); err == nil {
			t.Errorf("%s list on a closed store", kind)
		}
	}
	if _, err := m.users(ctx, "ws", func(string, []domain.ServiceVolume, []string) bool { return true }); err == nil {
		t.Error("users on a closed store")
	}
	if _, err := m.MountingVolumes(ctx, "ws"); err == nil {
		t.Error("volume users on a closed store")
	}
	for _, kind := range []string{"secret", "config", "network"} {
		if err := (map[string]desk.Ops{"secret": secretKind{m}, "config": configKind{m}, "network": m.Supply().NetworkOps()})[kind].Remove(ctx, "ws", objOf(kind, "x", nil), Opts{}); err == nil {
			t.Errorf("%s remove on a closed store", kind)
		}
	}
}

// failVault refuses to seal.
type failVault struct{ Vault }

func (failVault) EncryptJSON(context.Context, string, any) ([]byte, error) {
	return nil, errors.New("vault sealed")
}

func TestStoreKindsSaveErrors(t *testing.T) {
	m, _ := objSetup(t)
	ctx := context.Background()
	for _, kind := range []string{"secret", "config", "network", "volume"} {
		o := objOf(kind, "x", nil)
		o.Project = "nope"
		if _, err := m.Create(ctx, "ws", o, Opts{}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s, unknown project: %v", kind, err)
		}
		if _, err := m.Create(ctx, "ws", o, Opts{DryRun: true}); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s, unknown project, dry run: %v", kind, err)
		}
	}
	m.Vault = failVault{m.Vault}
	if _, err := m.Create(ctx, "ws", objOf("secret", "s", map[string]any{"data": map[string]any{"A": "1"}}), Opts{}); err == nil || !strings.Contains(err.Error(), "vault sealed") {
		t.Fatalf("seal error: %v", err)
	}
}

// Pods and deployments count as users of what they mount, join and read;
// a change of a secret or config wakes the orchestrator.
func TestStoreKindsUsedByWorkloads(t *testing.T) {
	m, st := objSetup(t)
	ctx := context.Background()
	m.Orch = orchestrator.New(st, nil, quietLog())
	for _, o := range []resource.Object{
		objOf("volume", "data", nil),
		objOf("network", "back", nil),
		objOf("secret", "db", map[string]any{"data": map[string]any{"P": "x"}}),
		objOf("config", "web", map[string]any{"data": map[string]any{"M": "x"}}),
	} {
		if _, err := m.Create(ctx, "ws", o, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	ref := domain.VolumeDisk("ws", "data")
	if _, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: "ws", Name: "api", Image: "nginx:1", Replicas: 1, Network: "back",
		Volumes:   []domain.ServiceVolume{{Source: ref, Target: "/data"}},
		SecretEnv: map[string]domain.SecretRef{"P": {Secret: "db", Key: "P"}}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.SaveService(ctx, domain.Service{WorkspaceID: "ws", Name: "one", Kind: domain.KindPod, Image: "nginx:1", Replicas: 1,
		Restart: "always", Network: "back", SecretEnv: map[string]domain.SecretRef{"M": {Config: "web", Key: "M"}}}); err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string]string{"volume/data": "[deployment/api]", "network/back": "[deployment/api pod/one]",
		"secret/db": "[deployment/api]", "config/web": "[pod/one]"} {
		k, name, _ := strings.Cut(kind, "/")
		got, err := m.Get(ctx, "ws", k, name)
		if err != nil || fmt.Sprint(statusDetails(got)["usedBy"]) != want || got.Status.State != resource.StateReady {
			t.Errorf("%s used by: %+v %v", kind, got.Status, err)
		}
		if _, err := m.Delete(ctx, "ws", k, name, Opts{}); !errors.Is(err, domain.ErrConflict) {
			t.Errorf("%s delete in use: %v", kind, err)
		}
	}
	// Changing a secret kicks the orchestrator (it does not block).
	for i := range 3 {
		if _, err := m.Edit(ctx, "ws", "secret", "db", resource.Object{Spec: map[string]any{"data": map[string]any{"P": fmt.Sprint(i)}}}, Opts{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Edit(ctx, "ws", "config", "web", resource.Object{Spec: map[string]any{"data": map[string]any{"M": "y"}}}, Opts{}); err != nil {
		t.Fatal(err)
	}
}

func TestKeyCount(t *testing.T) {
	if keyCount(1) != "1 key" || keyCount(0) != "0 keys" || keyCount(3) != "3 keys" {
		t.Fatal(keyCount(1), keyCount(0), keyCount(3))
	}
}
