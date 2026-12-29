package workload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/desk"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/infra/supply"
	"capivaraflow/internal/runconfig"
	"capivaraflow/internal/store"
)

// harness: this part on its own, with no engine and nobody in front of it.

func setup(t *testing.T) *Desk {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var m *Desk
	m = New(st, Config{Store: st, Vault: plainVault{}, Supply: func() *supply.Desk { return supply.New(st, supply.Config{Store: st, Users: m}) }})
	return m
}

// plainVault keeps what it is given as it is: the sealing is the vault's.
type plainVault struct{}

func (plainVault) EncryptJSON(_ context.Context, _ string, v any) ([]byte, error) {
	return json.Marshal(v)
}
func (plainVault) DecryptJSON(_ context.Context, _ string, b []byte, out any) error {
	return json.Unmarshal(b, out)
}

func secretOf(spec map[string]any) resource.Object {
	return resource.Object{Kind: "secret", Name: "db", Spec: spec}
}

func TestSecretFullData(t *testing.T) {
	m := setup(t)
	ctx := context.Background()
	if err := m.Secrets().Save(ctx, "ws", secretOf(map[string]any{"data": map[string]any{"A": "1", "B": "2"}}), nil, desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	// fullData itself removes a null key and clears on data: null.
	data, err := (secretKind{m}).fullData(ctx, "ws", secretOf(map[string]any{"data": map[string]any{"A": nil, "C": 3}}))
	if err != nil || data["C"] != "3" || data["B"] != "2" {
		t.Fatalf("fullData: %v %v", data, err)
	}
	if _, ok := data["A"]; ok {
		t.Fatalf("fullData kept A: %v", data)
	}
	data, err = (secretKind{m}).fullData(ctx, "ws", secretOf(map[string]any{"data": nil}))
	if err != nil || len(data) != 0 {
		t.Fatalf("fullData with data: null: %v %v", data, err)
	}
	if _, err := (secretKind{m}).fullData(ctx, "ws", secretOf(map[string]any{"data": "x"})); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("fullData of a string: %v", err)
	}
}

func TestSourceKeys(t *testing.T) {
	if err := sourceData(map[string]string{"": "v"}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("empty key: %v", err)
	}
	if err := sourceData(map[string]string{strings.Repeat("k", 254): "v"}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("long key: %v", err)
	}
}

func TestHelperVolumes(t *testing.T) {
	vols := []domain.ServiceVolume{{Source: "a", Target: "/a"}}
	got := withHelperVolumes(vols, []domain.Helper{{Volumes: []domain.ServiceVolume{{Source: "b", Target: "/b"}}}})
	if len(got) != 2 || got[1].Source != "b" || len(vols) != 1 {
		t.Fatalf("with helper volumes: %+v", got)
	}
}

func TestServicePieces(t *testing.T) {
	if p, err := targetPort(resource.ServiceSpec{Ports: []resource.Port{{Port: 80}}}, 0); err != nil || p != 80 {
		t.Fatalf("target port: %d %v", p, err)
	}
	if _, err := targetPort(resource.ServiceSpec{}, 0); err == nil {
		t.Fatal("no ports")
	}
	if labelsMatch(nil, map[string]string{"a": "b"}) || !labelsMatch(map[string]string{"a": "b"}, map[string]string{"a": "b", "c": "d"}) {
		t.Fatal("labels match")
	}
	if labelText(map[string]string{"b": "2", "a": "1"}) != "a=1, b=2" {
		t.Fatal("label text")
	}
}

// No secret named, or only a config, needs no permission; no registry named
// needs no connections.
func TestReferencesThatAskNothing(t *testing.T) {
	m := setup(t)
	m.refs = &runconfig.Resolver{}
	ctx := context.Background()
	// A secret that names no "secret/" prefix (a config) never asks.
	if err := m.checkSecrets(ctx, "ws", nil, []string{"config/web"}, runconfig.Config{}); err != nil {
		t.Fatalf("config reference: %v", err)
	}
	if err := m.checkSecrets(ctx, "ws", nil, nil, runconfig.Config{}); err != nil {
		t.Fatalf("no reference: %v", err)
	}
	m.refs = nil
	if err := m.checkRegistry(ctx, "ws", "alpine:3", ""); err != nil {
		t.Fatalf("no registry named: %v", err)
	}
}

func TestKeyCount(t *testing.T) {
	if keyCount(1) != "1 key" || keyCount(0) != "0 keys" || keyCount(3) != "3 keys" {
		t.Fatal(keyCount(1), keyCount(0), keyCount(3))
	}
}

// noExec is an engine that cannot run commands in containers.
type noExec struct{ container.Engine }

func TestExecNeedsAnExecer(t *testing.T) {
	m := setup(t)
	m.engine = noExec{}
	_, err := m.execIn(context.Background(), domain.Service{WorkspaceID: "ws", Name: "x"}, "", []string{"ls"})
	if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "cannot run commands") {
		t.Fatalf("exec: %v", err)
	}
}

func TestWorkloadStatusReasons(t *testing.T) {
	copy := domain.Service{}
	dep := domain.Service{}
	older := []domain.ServiceReplica{{Name: "a", State: "running", Ready: true}, {Name: "b", State: "exited", Current: true, ExitCode: 1}}
	for name, tc := range map[string]struct {
		s                      domain.Service
		st                     domain.ServiceStatus
		state, reason, summary string
		msg                    string
	}{
		"stopped":        {domain.Service{Stopped: true}, domain.ServiceStatus{}, resource.StateStopped, "", "stopped", ""},
		"zero replicas":  {dep, domain.ServiceStatus{Desired: 0}, resource.StateStopped, "", "0 copies", ""},
		"copy ended":     {domain.Service{Stopped: true, Restart: "never"}, domain.ServiceStatus{Replicas: []domain.ServiceReplica{{State: "exited", ExitCode: 3}}}, resource.StateStopped, "", "ended (exit 3)", ""},
		"copy stopped":   {domain.Service{Stopped: true}, domain.ServiceStatus{Replicas: []domain.ServiceReplica{{State: "running"}}}, resource.StateStopped, "", "stopped", ""},
		"nothing runs":   {dep, domain.ServiceStatus{Desired: 1, LastError: "copies keep stopping (last exit code 2)", Rollout: &domain.RolloutStatus{State: "failed", Reason: "version 1: crashed"}}, resource.StateFailed, "CrashLoop", "0/1 ready", "copies keep stopping (last exit code 2)"},
		"rollout failed": {dep, domain.ServiceStatus{Desired: 2, Ready: 2, Rollout: &domain.RolloutStatus{State: "failed", Reason: "deadline"}}, resource.StateFailed, "RolloutFailed", "2/2 ready", "deadline"},
		"rolled back": {dep, domain.ServiceStatus{Desired: 1, Ready: 1, Rollout: &domain.RolloutStatus{State: "rolled-back", Reason: "version 5: its copies kept crashing", RestoredFrom: 4}},
			resource.StateReady, "RolledBack", "1/1 ready", "version 5 was refused: its copies kept crashing; version 4 is back in its place"},
		"rolling back": {dep, domain.ServiceStatus{Desired: 1, Updating: true, Rollout: &domain.RolloutStatus{State: "rolled-back", Reason: "version 5: its copies kept crashing", RestoredFrom: 4}},
			resource.StateProgressing, "RolledBack", "0/1 ready", "version 5 was refused: its copies kept crashing; version 4 is back in its place"},
		"rolled back, and broken too": {dep, domain.ServiceStatus{Desired: 1, LastError: "copy a stopped (exit code 1)", Rollout: &domain.RolloutStatus{State: "rolled-back", Reason: "version 5: late", RestoredFrom: 4}},
			resource.StateFailed, "CrashLoop", "0/1 ready", "copy a stopped (exit code 1)"},
		"ready":          {dep, domain.ServiceStatus{Desired: 2, Ready: 2, Rollout: &domain.RolloutStatus{State: "complete"}}, resource.StateReady, "", "2/2 ready", ""},
		"error":          {copy, domain.ServiceStatus{Desired: 1, LastError: "pull access denied"}, resource.StateFailed, "ImageError", "0/1 ready", "pull access denied"},
		"error, some up": {dep, domain.ServiceStatus{Desired: 2, Ready: 1, LastError: "exited with 1"}, resource.StateProgressing, "CrashLoop", "1/2 ready", "exited with 1"},
		"starting":       {dep, domain.ServiceStatus{Desired: 2}, resource.StateProgressing, "Starting", "0/2 ready", ""},
		"the new version starts, the one before answers": {dep, domain.ServiceStatus{Desired: 1, Updating: true, Replicas: older}, resource.StateProgressing, "Updating", "0/1 ready, 1 of the version before", ""},
		"the new version is in trouble": {dep, domain.ServiceStatus{Desired: 1, Updating: true, Replicas: older, LastError: "copy b stopped (exit code 1)"},
			resource.StateProgressing, "Updating", "0/1 ready, 1 of the version before", "copy b stopped (exit code 1)"},
		"the new version was given up on, and the one before stays": {dep, domain.ServiceStatus{Desired: 1, Updating: true, Replicas: older, LastError: "copy b stopped (exit code 1)",
			Rollout: &domain.RolloutStatus{State: "failed", Reason: "version 2: its copies kept crashing"}},
			resource.StateFailed, "RolloutFailed", "0/1 ready, 1 of the version before", "version 2: its copies kept crashing; the version before goes on answering"},
		"updating": {dep, domain.ServiceStatus{Desired: 2, Ready: 2, Updating: true}, resource.StateProgressing, "Updating", "2/2 ready", ""},
	} {
		got := workloadStatus(tc.s, tc.st)
		if got.State != tc.state || got.Reason != tc.reason || got.Summary != tc.summary || got.Message != tc.msg {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestWorkloadErrorReason(t *testing.T) {
	for msg, want := range map[string]string{
		"pull access denied":        "ImageError",
		"manifest unknown":          "ImageError",
		"no such Image":             "ImageError",
		"secret db is missing":      "ConfigError",
		"config web has no key":     "ConfigError",
		"over the workspace quota":  "QuotaExceeded",
		"memory limit":              "QuotaExceeded",
		"exited with code 1":        "CrashLoop",
		"it crashed":                "CrashLoop",
		"something else went wrong": "Error",
		"":                          "Error",
	} {
		if got := errorReason(msg); got != want {
			t.Errorf("%q: %s, want %s", msg, got, want)
		}
	}
}

// A container part goes out to the spec and back unchanged, through its
// short forms ("data:/data:ro", a value for a plain variable).
func TestWorkloadContainerRoundTrip(t *testing.T) {
	m := setup(t)
	ctx := context.Background()
	if err := m.supply().VolumeOps().Save(ctx, "system", resource.Object{Kind: "volume", Name: "data"}, nil, desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	if err := m.supply().NetworkOps().Save(ctx, "system", resource.Object{Kind: "network", Name: "backnet"}, nil, desk.Opts{}); err != nil {
		t.Fatal(err)
	}
	ref := domain.VolumeDisk("system", "data")
	env := map[string]string{"PLAIN": "v"}
	secretEnv := map[string]domain.SecretRef{"PASS": {Secret: "db", Key: "pw"}, "MODE": {Config: "web", Key: "mode"}}
	files := []domain.ConfigFile{{Path: "/etc/a", Content: "x", Mode: "0600"}, {Path: "/etc/b", Secret: "db", Key: "pw"}}
	vols := []domain.ServiceVolume{{Source: ref, Target: "/data", ReadOnly: true}, {Source: "/srv/www", Target: "/www"}}
	lc := domain.Lifecycle{StopSignal: "SIGINT", StopTimeoutSec: 5, LogMaxSizeMB: 2, LogMaxFiles: 3}
	c := containerOut("img:1", "hub", []string{"a", "b"}, env, secretEnv, files, vols, "backnet", 64, 0.5, lc, map[string]string{ref: "data"})

	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"PLAIN":"v"`, `"volumes":["data:/data:ro","/srv/www:/www"]`, `"network":"backnet"`, `"PASS":{"secret":"db","key":"pw"}`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s lacks %s", b, want)
		}
	}
	var back resource.Container
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, c) {
		t.Fatalf("JSON round trip:\n%+v\n%+v", back, c)
	}
	p, err := m.containerIn(ctx, "system", back)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.env, env) || !reflect.DeepEqual(p.secretEnv, secretEnv) || !reflect.DeepEqual(p.files, files) ||
		!reflect.DeepEqual(p.vols, vols) || p.network != "backnet" || p.lifecycle != lc {
		t.Fatalf("back in: %+v", p)
	}

	// The default network is left out; a volume not known by its folder
	// keeps the folder's name.
	c = containerOut("img:1", "", nil, nil, nil, nil, []domain.ServiceVolume{{Source: "gone", Target: "/g"}}, domain.NetworkDefault, 0, 0, domain.Lifecycle{}, nil)
	if c.Network != "" || c.Env != nil || c.Volumes[0].Volume != "gone" {
		t.Fatalf("defaults: %+v", c)
	}
	p, err = m.containerIn(ctx, "system", resource.Container{Network: "none"})
	if err != nil || p.network != domain.NetworkNone || p.env != nil {
		t.Fatalf("no network: %+v %v", p, err)
	}

	// Probes.
	if healthOut(nil) != nil || probeIn(nil) != nil || probeOut(nil) != nil {
		t.Fatal("nil probes")
	}
	pr := &domain.Probe{Type: "http", Path: "/h", Port: 80, Command: []string{"x"}, InitialDelaySec: 1, PeriodSec: 2, TimeoutSec: 3, FailureThreshold: 4}
	h := healthOut(&domain.ServiceHealth{Liveness: pr})
	if h.Startup != nil || !reflect.DeepEqual(probeIn(h.Liveness), pr) {
		t.Fatalf("probe round trip: %+v", h.Liveness)
	}
}

func TestWorkloadArgsAndBuffer(t *testing.T) {
	for _, tc := range []struct {
		v    any
		want []string
	}{
		{[]string{"a", "b"}, []string{"a", "b"}},
		{[]any{"a", 1}, []string{"a", "1"}},
		{"echo hi", []string{"sh", "-c", "echo hi"}},
		{"", nil},
		{42, nil},
		{nil, nil},
	} {
		if got := argStrings(map[string]any{"c": tc.v}, "c"); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%v: %v", tc.v, got)
		}
	}
	var b limitedBuffer
	big := bytes.Repeat([]byte("x"), 200<<10)
	for range 2 {
		if n, err := b.Write(big); n != len(big) || err != nil {
			t.Fatal(n, err)
		}
	}
	b.Write([]byte("more"))
	if b.Len() != 256<<10 || len(b.String()) != 256<<10 {
		t.Fatalf("kept %d bytes", b.Len())
	}
	// io.Copy from a file goes through Write too, and keeps to the limit.
	var c limitedBuffer
	f, _ := os.CreateTemp(t.TempDir(), "big")
	f.Write(bytes.Repeat([]byte("y"), 1<<20))
	f.Seek(0, 0)
	io.Copy(&c, f)
	f.Close()
	if c.Len() != 256<<10 {
		t.Fatalf("io.Copy kept %d bytes", c.Len())
	}
}
