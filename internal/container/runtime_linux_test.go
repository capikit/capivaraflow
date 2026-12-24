package container

import (
	"context"
	"net/http"
	"net/http/httptest"

	"capivaraflow/internal/docker"
	"os"
	"strings"
	"testing"
	"time"
)

// How a container runs past its image: entrypoint and folder, read-only
// files with folders in memory, more hosts and other name servers.
func TestRuntimeOptions(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	run := func(s Spec) Result {
		t.Helper()
		s.Image = "test/app:1"
		res, err := n.RunOnce(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	if res := run(Spec{Entrypoint: []string{"/bin/app"}, Cmd: []string{"pwd"}, WorkDir: "/data"}); strings.TrimSpace(res.Stdout) != "/data" {
		t.Fatalf("entrypoint and folder: %+v", res)
	}
	ro := Spec{ReadOnly: true, Tmpfs: []Tmpfs{{Target: "/scratch", SizeMB: 1}}}
	ro.Cmd = []string{"/bin/app", "write", "/data/x", "no"}
	if res := run(ro); res.ExitCode == 0 || !strings.Contains(res.Stderr, "read-only") {
		t.Fatalf("read-only files written: %+v", res)
	}
	ro.Cmd = []string{"/bin/app", "write", "/scratch/x", "yes"}
	if res := run(ro); res.ExitCode != 0 {
		t.Fatalf("tmpfs not writable: %+v", res)
	}
	// A tmpfs is empty at every start.
	ro.Cmd = []string{"/bin/app", "cat", "/scratch/x"}
	if res := run(ro); !strings.Contains(res.Stdout, "missing") {
		t.Fatalf("tmpfs kept: %+v", res)
	}
	// The read-only container still has its own /etc files.
	res := run(Spec{ReadOnly: true, Hosts: map[string]string{"db.local": "10.1.2.3", "a.local": "10.1.2.4"}, DNS: []string{"9.9.9.9"},
		Cmd: []string{"/bin/app", "cat", "/etc/hosts", "/etc/resolv.conf"}})
	if !strings.Contains(res.Stdout, "10.1.2.4\ta.local\n10.1.2.3\tdb.local") || !strings.Contains(res.Stdout, "/etc/resolv.conf: nameserver 9.9.9.9\n") {
		t.Fatalf("hosts and dns: %q", res.Stdout)
	}
}

// The same options reach Docker.
func TestDockerSpecRuntime(t *testing.T) {
	ds := Docker{}.spec(Spec{Name: "a", Image: "x", ReadOnly: true, DNS: []string{"1.1.1.1"},
		Tmpfs: []Tmpfs{{Target: "/tmp"}, {Target: "/run", SizeMB: 8}}, Hosts: map[string]string{"b": "10.0.0.2", "a": "10.0.0.1"},
		Entrypoint: []string{"/bin/sh"}, User: "1000", WorkDir: "/app"})
	if !ds.ReadOnly || ds.DNS[0] != "1.1.1.1" || ds.Tmpfs["/tmp"] != TmpfsDefaultMB || ds.Tmpfs["/run"] != 8 ||
		strings.Join(ds.ExtraHosts, ",") != "a:10.0.0.1,b:10.0.0.2" || ds.Entrypoint[0] != "/bin/sh" || ds.User != "1000" || ds.WorkingDir != "/app" {
		t.Fatalf("docker spec: %+v", ds)
	}
}

// A running container gets a chosen signal, is frozen and thawed, and has
// its limits changed without a restart.
func TestControls(t *testing.T) {
	n := engine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// trap 10 (SIGUSR1) 21: exits with 21 when it gets the signal.
	info, err := n.Run(ctx, Spec{Image: "test/app:1", Cmd: []string{"/bin/app", "trap", "10", "21"}, MemoryMB: 64})
	if err != nil {
		t.Fatal(err)
	}
	waitReady(t, n, info.ID)
	for _, bad := range []string{"SIGNOPE", "SIGSTOP", "cont"} {
		if err := n.Signal(ctx, info.ID, bad); err == nil {
			t.Fatalf("signal %s accepted", bad)
		}
	}

	pauseErr := n.Pause(ctx, info.ID)
	if pauseErr == nil {
		if got, _ := n.Inspect(ctx, info.ID); got.State != StatePaused {
			t.Fatalf("paused: %s", got.State)
		}
		if list, _ := n.List(ctx, nil, false); len(list) != 1 {
			t.Fatal("a paused container is not listed as running")
		}
		if err := n.Signal(ctx, info.ID, "USR1"); err == nil || !strings.Contains(err.Error(), "paused") {
			t.Fatalf("signal while paused: %v", err)
		}
		if err := n.Resume(ctx, info.ID); err != nil {
			t.Fatal(err)
		}
		if got, _ := n.Inspect(ctx, info.ID); got.State != "running" {
			t.Fatalf("resumed: %s", got.State)
		}
		if err := n.SetLimits(ctx, info.ID, 128, 0.5); err != nil {
			t.Fatal(err)
		}
		if got, _ := n.Inspect(ctx, info.ID); got.State != "running" {
			t.Fatal("changing limits stopped it")
		}
		if raw, ok := n.cg.read(info.ID); !ok || raw.memLimit != 128<<20 {
			t.Fatalf("memory limit: %+v", raw)
		}
	} else if !strings.Contains(pauseErr.Error(), "cgroup") {
		t.Fatalf("pause: %v", pauseErr)
	} else {
		if strings.Contains(os.Getenv("CAPIVARAFLOW_TEST_REQUIRE"), "limits") {
			t.Fatal(pauseErr)
		}
		t.Logf("no cgroups here: %v", pauseErr)
	}

	if err := n.Signal(ctx, info.ID, "SIGUSR1"); err != nil {
		t.Fatal(err)
	}
	if code, err := n.Wait(ctx, info.ID); err != nil || code != 21 {
		t.Fatalf("after SIGUSR1: %d %v", code, err)
	}
	if err := n.Signal(ctx, info.ID, "HUP"); err != ErrNotRunning {
		t.Fatalf("signal to a stopped container: %v", err)
	}
	if err := n.Pause(ctx, "nope"); err != ErrNotFound {
		t.Fatalf("pause of none: %v", err)
	}
}

// The Docker engine passes the controls on, with the signal's full name.
func TestDockerControls(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path[strings.LastIndex(r.URL.Path, "/"):]+"?"+r.URL.RawQuery)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c, _ := docker.New(srv.URL)
	d := Docker{C: c}
	ctx := context.Background()
	if err := d.Signal(ctx, "a", "nope"); err == nil {
		t.Fatal("bad signal accepted")
	}
	for _, err := range []error{d.Signal(ctx, "a", "hup"), d.Pause(ctx, "a"), d.Resume(ctx, "a"), d.SetLimits(ctx, "a", 0, 0)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(seen, ",") != "/kill?signal=SIGHUP,/pause?,/unpause?,/update?" {
		t.Fatalf("calls: %v", seen)
	}
}
